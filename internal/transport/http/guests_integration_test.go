//go:build integration

package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"
	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws"
	wsdto "github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
	"github.com/arrowwhi/messenger-stream/internal/usecase/ice"
)

func init() {
	frameDefs[wsdto.TypeCallGuestLink] = "ServerCallGuestLink"
	frameDefs[wsdto.TypePong] = "ServerPong"
}

// guestStack — сервер со всеми слоями, как в app: хаб, чаты, звонки с
// сигнализацией, гостевые ссылки и сессии.
type guestStack struct {
	addr, base string
	group      int64
	ids        map[string]int64
	tokens     *memory.GuestTokenStore
	logs       *logSink
	stop       func()
	runDone    chan struct{}
}

func startGuestStack(ctx context.Context, t *testing.T) *guestStack {
	t.Helper()
	pool := startWSTestPostgres(ctx, t)
	hasher, err := password.New(password.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	authSvc, err := auth.NewService(auth.Deps{
		Users: postgres.NewUserRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Invites: postgres.NewInviteRepo(pool), Tx: postgres.NewTransactor(pool), Hasher: hasher,
	})
	if err != nil {
		t.Fatal(err)
	}
	st := &guestStack{ids: map[string]int64{}}
	for _, login := range []string{"anna", "boris"} {
		u, err := authSvc.CreateUser(ctx, login, login, "", wsTestPassword)
		if err != nil {
			t.Fatalf("create %s: %v", login, err)
		}
		st.ids[login] = u.ID
	}
	group, err := postgres.NewChatRepo(pool).CreateGroup(ctx, st.ids["anna"], "Поход", []int64{st.ids["boris"]})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	st.group = group.ID

	rooms := memory.NewCallStore()
	st.tokens = memory.NewGuestTokenStore()
	sessions, err := guest.NewSessions(guest.SessionsDeps{Rooms: rooms, Tokens: st.tokens})
	if err != nil {
		t.Fatal(err)
	}
	st.addr = freeAddr(t) //nolint:contextcheck // свободный порт ищется без контекста
	st.base = "http://" + st.addr
	members := postgres.NewChatMemberRepo(pool)
	hub, err := ws.NewHub(ws.Deps{
		Auth: authSvc, Members: members, Guests: ws.GuestAuth(sessions), PublicURL: st.base,
	}, ws.HubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	var signaling *calluc.Signaling
	chatSvc, err := chatuc.NewService(chatuc.Deps{
		Chats: postgres.NewChatRepo(pool), Members: members,
		Messages: postgres.NewChatMessageRepo(pool), Reactions: postgres.NewChatReactionRepo(pool),
		Tx: postgres.NewTransactor(pool), Events: hub, Calls: rosterFunc(func(ctx context.Context, chatID, userID int64) {
			signaling.RemoveUser(ctx, chatID, userID)
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	callSvc, err := calluc.NewService(calluc.Deps{
		Rooms: rooms, Chats: postgres.NewChatRepo(pool), Members: members, Users: postgres.NewUserRepo(pool),
	})
	if err != nil {
		t.Fatal(err)
	}
	signaling, err = calluc.NewSignaling(calluc.SignalingDeps{
		Calls: callSvc, Events: hub, Members: members, UserChats: members, Records: chatSvc,
		GuestTokens: st.tokens, GuestConns: hub,
	})
	if err != nil {
		t.Fatal(err)
	}
	ws.RegisterCalls(hub, signaling)
	guestSvc, err := guest.NewService(guest.Deps{
		Rooms: rooms, Tokens: st.tokens, Chats: postgres.NewChatRepo(pool), Members: members,
		Links: signaling, PublicURL: st.base,
	})
	if err != nil {
		t.Fatal(err)
	}
	iceSvc, err := ice.NewService(ice.Config{
		STUNURLs: []string{"stun:turn.example.com:3478"},
		TURNURLs: []string{"turn:turn.example.com:3478?transport=udp"},
		Secret:   "integration-secret-0123456789abcdef",
		TTL:      6 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}

	st.logs = captureLogs(t)

	host, port, _ := net.SplitHostPort(st.addr)
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, DefaultTimeouts(wsTestShutdownTimeout), 0, health.New(),
		signaling.Shutdown, hub.Shutdown)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA:     handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		WS:      hub,
		WSGuest: hub.GuestHandler(),
		API: &APIDeps{
			Auth: authSvc, Chats: chatSvc, Calls: callSvc, WSSessions: hub, ICE: iceSvc,
			Guests: middleware.GuestAuth(sessions), GuestLinks: guestSvc, GuestAccess: guestSvc,
		},
	})
	runCtx, stop := context.WithCancel(ctx)
	runErr := make(chan error, 1)
	st.runDone = make(chan struct{})
	st.stop = stop
	go func() {
		defer close(st.runDone)
		runErr <- srv.Run(runCtx)
	}()
	t.Cleanup(func() {
		stop()
		select {
		case <-st.runDone:
		case <-time.After(wsTestShutdownTimeout + time.Second):
		}
	})
	waitHealthy(ctx, t, st.base+"/healthz", runErr)
	return st
}

// shutdown останавливает сервер и ждёт записи access-лога о всех
// соединениях: users — /ws, guests — /ws/guest (сервер не должен писать в
// лог после возврата os.Stdout).
func (st *guestStack) shutdown(ctx context.Context, t *testing.T, users, guests int) {
	t.Helper()
	st.stop()
	select {
	case <-st.runDone:
	case <-ctx.Done():
		t.Fatal("server did not stop")
	}
	st.logs.waitForCount(ctx, t, `"path":"/ws"`, users)
	st.logs.waitForCount(ctx, t, `"path":"/ws/guest"`, guests)
}

// guestClient — соединение /ws/guest: кадры читает фоновая горутина, итог
// чтения (кадр закрытия) сохраняется.
type guestClient struct {
	*chatUser
	conn *websocket.Conn
	done chan struct{}
	err  error
}

// dialGuest открывает /ws/guest и шлёт guest.auth с токеном.
func dialGuest(ctx context.Context, t *testing.T, st *guestStack, name, token string) *guestClient {
	t.Helper()
	g := &guestClient{
		chatUser: &chatUser{t: t, ctx: ctx, name: name, base: st.base, frames: make(chan []byte, 64)},
		conn:     guestDial(ctx, t, st.addr),
		done:     make(chan struct{}),
	}
	go func() {
		defer close(g.done)
		defer close(g.frames)
		for {
			_, data, err := g.conn.Read(ctx)
			if err != nil {
				g.err = err
				return
			}
			g.frames <- data
		}
	}()
	wsSend(ctx, t, g.conn, `{"type":"guest.auth","payload":{"guest_token":"`+token+`"}}`)
	return g
}

func (g *guestClient) cmd(typ wsdto.Type, id string, payload any) {
	g.t.Helper()
	raw, err := json.Marshal(map[string]any{"type": typ, "id": id, "payload": payload})
	if err != nil {
		g.t.Fatal(err)
	}
	wsSend(g.ctx, g.t, g.conn, string(raw))
}

func (g *guestClient) ack(id string) wsdto.AckPayload {
	g.t.Helper()
	var a wsdto.AckPayload
	g.expect(wsdto.TypeAck, &a)
	if a.ID != id {
		g.t.Fatalf("%s: ack %q, want %q", g.name, a.ID, id)
	}
	return a
}

func (g *guestClient) error(id string, code wsdto.ErrorCode) {
	g.t.Helper()
	var e wsdto.ErrorPayload
	g.expect(wsdto.TypeError, &e)
	if e.ID != id || e.Code != code {
		g.t.Fatalf("%s: error %+v, want id %s code %s", g.name, e, id, code)
	}
}

// closed — кадров больше нет, соединение закрыто сервером с кодом code.
func (g *guestClient) closed(code websocket.StatusCode) {
	g.t.Helper()
	select {
	case data, ok := <-g.frames:
		if ok {
			g.t.Fatalf("%s: unexpected frame %s, want close %d", g.name, data, code)
		}
	case <-time.After(5 * time.Second):
		g.t.Fatalf("%s: not closed", g.name)
	}
	<-g.done
	if got := websocket.CloseStatus(g.err); got != code {
		g.t.Fatalf("%s: close %d (%v), want %d", g.name, got, g.err, code)
	}
}

// TestGuests_ThroughServer — полный путь гостя через настоящий сервер с
// PostgreSQL: пользователь входит в групповой звонок по WS и создаёт ссылку
// по REST; гость смотрит страницу входа, получает сессию и ICE по Bearer,
// проходит guest.auth (ready со своим звонком), входит call.join {} (call.state
// без ссылки), обменивается с пользователем call.signal и call.chat, не
// получает событий чатов и сводок; отзыв ссылки его не выгоняет; выход гасит
// токен (4401 и при повторном guest.auth). Затем второй гость остаётся, когда
// выходит последний пользователь: ему call.ended и закрытие 4401. Токены и
// имена гостей не попадают в лог.
func TestGuests_ThroughServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), wsTestOverallTimeout)
	defer cancel()
	st := startGuestStack(ctx, t)

	anna := newCallClient(ctx, t, st.addr, st.ids["anna"], "anna", "")
	boris := newCallClient(ctx, t, st.addr, st.ids["boris"], "boris", "")
	for _, c := range []*callClient{anna, boris} {
		c.expect(wsdto.TypeReady, nil)
	}
	summary := func(count int, users ...*callClient) {
		t.Helper()
		for _, u := range users {
			var p wsdto.CallSummaryPayload
			u.expect(wsdto.TypeCallSummary, &p)
			if p.ChatID != st.group || (count == 0) != (p.Call == nil) || (p.Call != nil && p.Call.Count != count) {
				t.Fatalf("%s: call.summary %+v, want count %d", u.name, p, count)
			}
		}
	}

	// ---------- Анна входит в звонок группы ----------
	anna.cmd(wsdto.TypeCallJoin, "j1", map[string]any{"chat_id": st.group})
	var stA wsdto.CallState
	anna.expect(wsdto.TypeCallState, &stA)
	summary(1, anna, boris)
	anna.ack("j1")
	callID := stA.CallID

	// ---------- ссылка ----------
	linkPath := fmt.Sprintf("/api/chats/%d/call/guest-link", st.group)
	var link dto.GuestLink
	anna.api(http.MethodPost, linkPath, nil, http.StatusCreated, "schemas/GuestLink.yaml", &link)
	var linkEv wsdto.CallGuestLinkPayload
	anna.expect(wsdto.TypeCallGuestLink, &linkEv)
	if linkEv.Link == nil || linkEv.Link.Token != link.Token || link.Url != st.base+"/g/"+link.Token {
		t.Fatalf("link %+v, event %+v", link, linkEv)
	}
	anna.api(http.MethodPost, linkPath, nil, http.StatusOK, "schemas/GuestLink.yaml", nil)
	boris.quiet() // не в звонке — ссылку не получает

	// ---------- гость: страница входа, сессия, ICE ----------
	status, body := guestRequest(ctx, t, http.MethodGet, st.base+"/api/guest/"+link.Token, "", "", "", "")
	if status != http.StatusOK || !strings.Contains(string(body), `"chat_title":"Поход"`) || !strings.Contains(string(body), `"count":1`) {
		t.Fatalf("preview: %d %s", status, body)
	}
	kate := newGuestSession(ctx, t, st, link.Token, "Катя")
	status, body = guestRequest(ctx, t, http.MethodGet, st.base+"/api/calls/ice", "", "", kate.GuestToken, "")
	if status != http.StatusOK || !strings.Contains(string(body), ":g-"+kate.Peer.PeerId) {
		t.Fatalf("guest ICE: %d %s", status, body)
	}
	if status, _ = guestRequest(ctx, t, http.MethodGet, st.base+"/api/chats", "", "", kate.GuestToken, ""); status != http.StatusUnauthorized {
		t.Errorf("guest bearer on /api/chats: %d", status)
	}

	// ---------- guest.auth → ready со своим звонком ----------
	g := dialGuest(ctx, t, st, "kate", kate.GuestToken)
	var ready wsdto.ReadyPayload
	g.expect(wsdto.TypeReady, &ready)
	if ready.UserID != nil || ready.Peer == nil || ready.Peer.PeerId != kate.Peer.PeerId || ready.ServerTime.IsZero() ||
		len(ready.Calls) != 1 || ready.Calls[0].CallId != callID || len(ready.Ringing) != 0 {
		t.Fatalf("guest ready = %+v", ready)
	}
	bad := dialGuest(ctx, t, st, "bad", "not-a-token")
	bad.closed(wsdto.CloseUnauthorized)

	// ---------- call.join {} ----------
	g.cmd(wsdto.TypeCallJoin, "gj0", map[string]any{"chat_id": st.group})
	g.error("gj0", wsdto.ErrBadRequest)
	g.cmd(wsdto.TypeCallJoin, "gj", map[string]any{})
	var stG wsdto.CallState
	g.expect(wsdto.TypeCallState, &stG)
	a := g.ack("gj")
	if a.CallID == nil || *a.CallID != callID || stG.CallID != callID || stG.GuestLink != nil ||
		stG.SelfPeerID != kate.Peer.PeerId || len(stG.Peers) != 2 || len(stG.Chat) != 1 ||
		stG.Chat[0].Kind != "system" || stG.Chat[0].Event == nil || *stG.Chat[0].Event != "joined" {
		t.Fatalf("guest join: ack %+v, state %+v", a, stG)
	}
	var pj wsdto.CallPeerPayload
	anna.expect(wsdto.TypeCallPeerJoined, &pj)
	if !pj.Peer.IsGuest || pj.Peer.PeerId != kate.Peer.PeerId || pj.Peer.UserId != nil {
		t.Fatalf("peer.joined %+v", pj.Peer)
	}
	var line wsdto.CallChatPayload
	anna.expect(wsdto.TypeCallChat, &line)
	if line.Message.Event == nil || *line.Message.Event != "joined" || line.Message.PeerID != kate.Peer.PeerId {
		t.Fatalf("joined line %+v", line.Message)
	}
	summary(2, anna, boris)

	// ---------- отказы гостю ----------
	g.cmd(wsdto.TypeCallScreenStart, "gs", map[string]any{"call_id": callID})
	g.error("gs", wsdto.ErrForbidden)
	g.cmd(wsdto.TypeTyping, "gt", map[string]any{"chat_id": st.group})
	g.error("gt", wsdto.ErrForbidden)
	g.cmd(wsdto.TypeCallMedia, "gm", map[string]any{"call_id": "00000000-0000-4000-8000-000000000000", "muted": true, "mic_available": true})
	g.error("gm", wsdto.ErrNotFound)

	// ---------- сигналы в обе стороны ----------
	g.cmd(wsdto.TypeCallSignalSend, "gsig", map[string]any{
		"call_id": callID, "to_peer_id": stA.SelfPeerID, "kind": "description", "data": map[string]any{"type": "offer", "sdp": "v=0\r\n"},
	})
	g.ack("gsig")
	var sig wsdto.CallSignalPayload
	anna.expect(wsdto.TypeCallSignal, &sig)
	if sig.FromPeerID != kate.Peer.PeerId || sig.Kind != wsdto.SignalDescription {
		t.Fatalf("signal to anna %+v", sig)
	}
	anna.cmd(wsdto.TypeCallSignalSend, "asig", map[string]any{
		"call_id": callID, "to_peer_id": kate.Peer.PeerId, "kind": "candidate", "data": nil,
	})
	anna.ack("asig")
	g.expect(wsdto.TypeCallSignal, &sig)
	if sig.FromPeerID != stA.SelfPeerID || sig.Kind != wsdto.SignalCandidate {
		t.Fatalf("signal to guest %+v", sig)
	}

	// ---------- чат звонка в обе стороны ----------
	g.cmd(wsdto.TypeCallChatSend, "gc", map[string]any{"call_id": callID, "client_id": "0f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11", "text": "Привет всем"})
	var msg wsdto.CallChatPayload
	g.expect(wsdto.TypeCallChat, &msg)
	g.ack("gc")
	anna.expect(wsdto.TypeCallChat, &msg)
	if msg.Message.Text == nil || *msg.Message.Text != "Привет всем" || !msg.Message.IsGuest {
		t.Fatalf("guest chat %+v", msg.Message)
	}
	// Повтор client_id — только ack.
	g.cmd(wsdto.TypeCallChatSend, "gc2", map[string]any{"call_id": callID, "client_id": "0f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11", "text": "Привет всем"})
	g.ack("gc2")
	anna.cmd(wsdto.TypeCallChatSend, "ac", map[string]any{"call_id": callID, "client_id": "1f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11", "text": "Привет, Катя"})
	anna.expect(wsdto.TypeCallChat, &msg)
	anna.ack("ac")
	g.expect(wsdto.TypeCallChat, &msg)
	if msg.Message.IsGuest || msg.Message.PeerID != stA.SelfPeerID {
		t.Fatalf("user chat to guest %+v", msg.Message)
	}

	// ---------- сообщение в чат группы: гостю ничего ----------
	boris.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/messages", st.group),
		map[string]any{"client_id": "2f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11", "text": "Я позже"}, http.StatusCreated, schemaMessage, nil)
	anna.expect(wsdto.TypeMessageNew, nil)
	anna.drain() // chat.read автора
	boris.drain()
	g.quiet()

	// ---------- отзыв ссылки вошедшего гостя не выгоняет ----------
	anna.api(http.MethodDelete, linkPath, nil, http.StatusNoContent, "", nil)
	anna.expect(wsdto.TypeCallGuestLink, &linkEv)
	if linkEv.Link != nil {
		t.Fatalf("guest_link after revoke %+v", linkEv)
	}
	if status, _ = guestRequest(ctx, t, http.MethodGet, st.base+"/api/guest/"+link.Token, "", "", "", ""); status != http.StatusNotFound {
		t.Errorf("preview after revoke: %d", status)
	}
	g.quiet()
	g.cmd(wsdto.TypePing, "gp", map[string]any{})
	g.expect(wsdto.TypePong, nil)
	g.ack("gp")

	// ---------- гость выходит: peer.left, ack, 4401; токен погас ----------
	g.cmd(wsdto.TypeCallLeave, "gl", map[string]any{"call_id": callID})
	var left wsdto.CallPeerLeftPayload
	g.expect(wsdto.TypeCallPeerLeft, &left)
	g.ack("gl")
	g.closed(wsdto.CloseUnauthorized)
	anna.expect(wsdto.TypeCallPeerLeft, &left)
	if left.PeerID != kate.Peer.PeerId || left.Reason != wsdto.LeftByUser {
		t.Fatalf("guest left %+v", left)
	}
	anna.expect(wsdto.TypeCallChat, &line)
	if line.Message.Event == nil || *line.Message.Event != "left" {
		t.Fatalf("left line %+v", line.Message)
	}
	summary(1, anna, boris)
	again := dialGuest(ctx, t, st, "kate-again", kate.GuestToken)
	again.closed(wsdto.CloseUnauthorized)
	if status, _ = guestRequest(ctx, t, http.MethodGet, st.base+"/api/calls/ice", "", "", kate.GuestToken, ""); status != http.StatusUnauthorized {
		t.Errorf("ICE with revoked guest token: %d", status)
	}

	// ---------- второй гость; последний пользователь выходит ----------
	anna.api(http.MethodPost, linkPath, nil, http.StatusCreated, "schemas/GuestLink.yaml", &link)
	anna.expect(wsdto.TypeCallGuestLink, &linkEv)
	oleg := newGuestSession(ctx, t, st, link.Token, "Олег")
	g2 := dialGuest(ctx, t, st, "oleg", oleg.GuestToken)
	g2.expect(wsdto.TypeReady, nil)
	g2.cmd(wsdto.TypeCallJoin, "g2j", map[string]any{})
	g2.expect(wsdto.TypeCallState, nil)
	g2.ack("g2j")
	anna.expect(wsdto.TypeCallPeerJoined, nil)
	anna.expect(wsdto.TypeCallChat, nil)
	summary(2, anna, boris)

	anna.cmd(wsdto.TypeCallLeave, "al", map[string]any{"call_id": callID})
	g2.expect(wsdto.TypeCallPeerLeft, &left)
	var ended wsdto.CallEndedPayload
	g2.expect(wsdto.TypeCallEnded, &ended)
	if ended.Reason != wsdto.EndEnded || ended.CallID != callID {
		t.Fatalf("guest call.ended %+v", ended)
	}
	g2.closed(wsdto.CloseUnauthorized) // ни call.summary, ни message.new гостю
	anna.expect(wsdto.TypeCallPeerLeft, nil)
	summary(0, anna, boris)
	anna.expect(wsdto.TypeMessageNew, nil) // call_ended в чат
	anna.ack("al")
	boris.expect(wsdto.TypeMessageNew, nil)

	again = dialGuest(ctx, t, st, "oleg-again", oleg.GuestToken)
	again.closed(wsdto.CloseUnauthorized)
	if n := len(st.tokens.CallIDs()); n != 0 {
		t.Errorf("guest tokens left after the call ended: %d calls", n)
	}

	// 2 соединения /ws; /ws/guest: kate, bad, kate-again, oleg, oleg-again.
	st.shutdown(ctx, t, 2, 5)
	logs := st.logs.String()
	for _, secret := range []string{kate.GuestToken, oleg.GuestToken, "Катя", "Олег", "Привет всем"} {
		if strings.Contains(logs, secret) {
			t.Errorf("%q leaked into the log", secret)
		}
	}
}

// guestSession — ответ POST /api/guest/{token}/session.
type guestSession struct {
	GuestToken string       `json:"guest_token"`
	Peer       dto.CallPeer `json:"peer"`
	CallID     string       `json:"call_id"`
}

func newGuestSession(ctx context.Context, t *testing.T, st *guestStack, linkToken, name string) guestSession {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{"name": name})
	status, body := guestRequest(ctx, t, http.MethodPost, st.base+"/api/guest/"+linkToken+"/session", st.base, "", "", string(raw))
	if status != http.StatusCreated {
		t.Fatalf("session: %d %s", status, body)
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/GuestSession", body)
	var s guestSession
	decodeInto(t, body, &s)
	return s
}

// guestRequest выполняет запрос и возвращает статус и тело. origin, cookie
// сессии и Bearer — пустые не ставятся.
func guestRequest(ctx context.Context, t *testing.T, method, url, origin, session, bearer, body string) (int, []byte) {
	t.Helper()
	var rd io.Reader = http.NoBody
	if body != "" {
		rd = bytes.NewReader([]byte(body))
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: middleware.SessionCookieName, Value: session})
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, out
}

// guestDial открывает /ws/guest с Origin сервера.
func guestDial(ctx context.Context, t *testing.T, addr string) *websocket.Conn {
	t.Helper()
	c, resp, err := websocket.Dial(ctx, "ws://"+addr+"/ws/guest", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://" + addr}},
	})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial /ws/guest: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}
