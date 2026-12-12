//go:build integration

package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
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
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws"
	wsdto "github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
)

func init() {
	for t, def := range map[wsdto.Type]string{
		wsdto.TypeCallSummary:     "ServerCallSummary",
		wsdto.TypeCallState:       "ServerCallState",
		wsdto.TypeCallPeerJoined:  "ServerCallPeerJoined",
		wsdto.TypeCallPeerUpdated: "ServerCallPeerUpdated",
		wsdto.TypeCallPeerLeft:    "ServerCallPeerLeft",
		wsdto.TypeCallScreen:      "ServerCallScreen",
		wsdto.TypeCallSignal:      "ServerCallSignal",
		wsdto.TypeCallChat:        "ServerCallChat",
		wsdto.TypeCallEnded:       "ServerCallEnded",
		wsdto.TypeAck:             "ServerAck",
		wsdto.TypeError:           "ServerError",
	} {
		frameDefs[t] = def
	}
}

// callClient — одно соединение /ws пользователя: кадры читает фоновая
// горутина, команды пишутся напрямую.
type callClient struct {
	*chatUser
	conn *websocket.Conn
}

func newCallClient(ctx context.Context, t *testing.T, addr string, id int64, login, token string) *callClient {
	t.Helper()
	base := "http://" + addr
	if token == "" {
		token = wsLogin(ctx, t, base, login)
	}
	u := &chatUser{t: t, ctx: ctx, name: login, id: id, base: base, token: token, frames: make(chan []byte, 64)}
	c := wsDial(ctx, t, addr, token)
	go func() {
		defer close(u.frames)
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			u.frames <- data
		}
	}()
	return &callClient{chatUser: u, conn: c}
}

// cmd отправляет команду с id.
func (c *callClient) cmd(typ wsdto.Type, id string, payload any) {
	c.t.Helper()
	raw, err := json.Marshal(map[string]any{"type": typ, "id": id, "payload": payload})
	if err != nil {
		c.t.Fatal(err)
	}
	wsSend(c.ctx, c.t, c.conn, string(raw))
}

// ack — следующий кадр — ack команды id.
func (c *callClient) ack(id string) wsdto.AckPayload {
	c.t.Helper()
	var a wsdto.AckPayload
	c.expect(wsdto.TypeAck, &a)
	if a.ID != id {
		c.t.Fatalf("%s: ack %q, want %q", c.name, a.ID, id)
	}
	return a
}

// drain выбрасывает всё, что пришло до паузы.
func (c *callClient) drain() {
	for {
		select {
		case <-c.frames:
		case <-time.After(chatQuiet):
			return
		}
	}
}

// TestCalls_EndToEnd — групповой звонок троих через настоящий сервер, хаб,
// сигнализацию и PostgreSQL: вход, сводки, пересылка сигнала, микрофон,
// экран, обрыв и возврат, выход последнего с call_ended в чате.
func TestCalls_EndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), wsTestOverallTimeout)
	defer cancel()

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
	ids := map[string]int64{}
	for _, login := range []string{"anna", "boris", "vera"} {
		u, err := authSvc.CreateUser(ctx, login, login, "", wsTestPassword)
		if err != nil {
			t.Fatalf("create %s: %v", login, err)
		}
		ids[login] = u.ID
	}

	// Сборка как в app: хаб, чат с выводом из звонка, звонки с записью в чат.
	members := postgres.NewChatMemberRepo(pool)
	hub, err := ws.NewHub(ws.Deps{Auth: authSvc, Members: members, PublicURL: "https://stream.example"}, ws.HubConfig{})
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
		Rooms: memory.NewCallStore(), Chats: postgres.NewChatRepo(pool), Members: members, Users: postgres.NewUserRepo(pool),
	})
	if err != nil {
		t.Fatal(err)
	}
	signaling, err = calluc.NewSignaling(calluc.SignalingDeps{
		Calls: callSvc, Events: hub, Members: members, UserChats: members, Records: chatSvc,
	})
	if err != nil {
		t.Fatal(err)
	}
	ws.RegisterCalls(hub, signaling)

	addr := freeAddr(t)
	host, port, _ := net.SplitHostPort(addr)
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, DefaultTimeouts(wsTestShutdownTimeout), 0, health.New(),
		signaling.Shutdown, hub.Shutdown)
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA:     handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		WS:      hub,
		WSGuest: hub.GuestHandler(),
		API:     &APIDeps{Auth: authSvc, Chats: chatSvc, Calls: callSvc, WSSessions: hub},
	})
	runCtx, stop := context.WithCancel(ctx)
	runErr := make(chan error, 1)
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		runErr <- srv.Run(runCtx)
	}()
	t.Cleanup(func() {
		stop()
		select {
		case <-runDone:
		case <-time.After(wsTestShutdownTimeout + time.Second):
		}
	})
	waitHealthy(ctx, t, "http://"+addr+"/healthz", runErr)

	anna := newCallClient(ctx, t, addr, ids["anna"], "anna", "")
	boris := newCallClient(ctx, t, addr, ids["boris"], "boris", "")
	vera := newCallClient(ctx, t, addr, ids["vera"], "vera", "")
	all := []*callClient{anna, boris, vera}
	for _, c := range all {
		c.expect(wsdto.TypeReady, nil)
	}

	var group dto.Chat
	anna.api(http.MethodPost, "/api/chats/group",
		map[string]any{"title": "Созвон", "member_ids": []int64{boris.id, vera.id}}, 201, schemaChat, &group)
	for _, c := range all {
		c.drain()
	}
	chatPath := fmt.Sprintf("/api/chats/%d", group.Id)

	// summary — следующий кадр — call.summary этого чата с count (0 — null).
	summary := func(c *callClient, count int) {
		t.Helper()
		var p wsdto.CallSummaryPayload
		c.expect(wsdto.TypeCallSummary, &p)
		if p.ChatID != group.Id || (count == 0) != (p.Call == nil) || (p.Call != nil && p.Call.Count != count) {
			t.Fatalf("%s: call.summary %+v, want count %d", c.name, p, count)
		}
	}
	// join — вход: остальным в комнате peer.joined, вошедшему call.state,
	// затем участникам чата сводка и вошедшему ack.
	join := func(c *callClient, id string, count int, others ...*callClient) wsdto.CallState {
		t.Helper()
		c.cmd(wsdto.TypeCallJoin, id, map[string]any{"chat_id": group.Id})
		for _, o := range others {
			var pj wsdto.CallPeerPayload
			o.expect(wsdto.TypeCallPeerJoined, &pj)
			if pj.Peer.UserId == nil || *pj.Peer.UserId != c.id {
				t.Fatalf("%s: peer.joined %+v", o.name, pj.Peer)
			}
		}
		var st wsdto.CallState
		c.expect(wsdto.TypeCallState, &st)
		for _, u := range all {
			if u.conn != nil {
				summary(u, count)
			}
		}
		a := c.ack(id)
		if a.CallID == nil || *a.CallID != st.CallID || len(st.Peers) != count || st.ChatID != group.Id {
			t.Fatalf("%s: ack %+v, state %+v", c.name, a, st)
		}
		return st
	}

	// ---------- вход троих ----------
	stA := join(anna, "j1", 1)
	if stA.Title == nil || *stA.Title != "Созвон" || stA.SelfPeerID == "" || stA.GuestLink != nil || len(stA.Chat) != 0 {
		t.Fatalf("anna call.state %+v", stA)
	}
	callID := stA.CallID
	stB := join(boris, "j2", 2, anna)
	stV := join(vera, "j3", 3, anna, boris)

	// REST: Chat.call показывает идущий звонок.
	var got dto.Chat
	boris.api(http.MethodGet, chatPath, nil, 200, schemaChat, &got)
	if got.Call == nil || got.Call.Count != 3 || got.Call.CallId != callID {
		t.Fatalf("Chat.call = %+v", got.Call)
	}

	// ---------- сигнал A → B; Вера ничего не получает ----------
	offer := map[string]any{"type": "offer", "sdp": "v=0\r\n"}
	anna.cmd(wsdto.TypeCallSignalSend, "s1", map[string]any{
		"call_id": callID, "to_peer_id": stB.SelfPeerID, "kind": "description", "data": offer,
	})
	anna.ack("s1")
	var sig wsdto.CallSignalPayload
	boris.expect(wsdto.TypeCallSignal, &sig)
	if sig.FromPeerID != stA.SelfPeerID || sig.Kind != wsdto.SignalDescription || sig.CallID != callID {
		t.Fatalf("call.signal %+v", sig)
	}
	var data map[string]any
	if err := json.Unmarshal(sig.Data, &data); err != nil || data["sdp"] != "v=0\r\n" {
		t.Fatalf("signal data %s: %v", sig.Data, err)
	}
	vera.quiet()

	// ---------- микрофон ----------
	anna.cmd(wsdto.TypeCallMedia, "m1", map[string]any{"call_id": callID, "muted": true, "mic_available": true})
	for _, c := range all {
		var upd wsdto.CallPeerPayload
		c.expect(wsdto.TypeCallPeerUpdated, &upd)
		if upd.Peer.PeerId != stA.SelfPeerID || !upd.Peer.Muted {
			t.Fatalf("%s: peer.updated %+v", c.name, upd.Peer)
		}
	}
	anna.ack("m1")

	// ---------- экран: старт, занятость, стоп ----------
	boris.cmd(wsdto.TypeCallScreenStart, "sc1", map[string]any{"call_id": callID})
	for _, c := range all {
		var sc wsdto.CallScreenPayload
		c.expect(wsdto.TypeCallScreen, &sc)
		if sc.PeerID == nil || *sc.PeerID != stB.SelfPeerID {
			t.Fatalf("%s: call.screen %+v", c.name, sc)
		}
	}
	boris.ack("sc1")
	vera.cmd(wsdto.TypeCallScreenStart, "sc2", map[string]any{"call_id": callID})
	var e wsdto.ErrorPayload
	vera.expect(wsdto.TypeError, &e)
	if e.ID != "sc2" || e.Code != wsdto.ErrScreenBusy {
		t.Fatalf("second screen: %+v", e)
	}
	boris.cmd(wsdto.TypeCallScreenStop, "sc3", map[string]any{"call_id": callID})
	for _, c := range all {
		var sc wsdto.CallScreenPayload
		c.expect(wsdto.TypeCallScreen, &sc)
		if sc.PeerID != nil {
			t.Fatalf("%s: call.screen stop %+v", c.name, sc)
		}
	}
	boris.ack("sc3")

	// ---------- обрыв Веры: остальным reconnecting ----------
	_ = vera.conn.CloseNow()
	for _, c := range []*callClient{anna, boris} {
		var upd wsdto.CallPeerPayload
		c.expect(wsdto.TypeCallPeerUpdated, &upd)
		if upd.Peer.PeerId != stV.SelfPeerID || !upd.Peer.Reconnecting {
			t.Fatalf("%s: reconnecting %+v", c.name, upd.Peer)
		}
	}

	// Вера вернулась: ready со звонком, повторный вход заменяет удержанное место.
	vera = newCallClient(ctx, t, addr, ids["vera"], "vera", vera.token)
	all[2] = vera
	var ready wsdto.ReadyPayload
	vera.expect(wsdto.TypeReady, &ready)
	if len(ready.Calls) != 1 || ready.Calls[0].CallId != callID || ready.Calls[0].Count != 3 {
		t.Fatalf("ready.calls %+v", ready.Calls)
	}
	vera.cmd(wsdto.TypeCallJoin, "j4", map[string]any{"chat_id": group.Id})
	for _, c := range []*callClient{anna, boris} {
		var left wsdto.CallPeerLeftPayload
		c.expect(wsdto.TypeCallPeerLeft, &left)
		if left.PeerID != stV.SelfPeerID || left.Reason != wsdto.LeftReplaced {
			t.Fatalf("%s: peer.left %+v", c.name, left)
		}
		c.expect(wsdto.TypeCallPeerJoined, nil)
	}
	var stV2 wsdto.CallState
	vera.expect(wsdto.TypeCallState, &stV2)
	for _, c := range all {
		summary(c, 3)
	}
	vera.ack("j4")
	if stV2.SelfPeerID == stV.SelfPeerID || len(stV2.Peers) != 3 {
		t.Fatalf("vera state after rejoin %+v", stV2)
	}

	// ---------- выходы; последний закрывает звонок ----------
	leave := func(c *callClient, id string, count int, others ...*callClient) {
		t.Helper()
		c.cmd(wsdto.TypeCallLeave, id, map[string]any{"call_id": callID})
		for _, o := range append(others, c) {
			var left wsdto.CallPeerLeftPayload
			o.expect(wsdto.TypeCallPeerLeft, &left)
			if left.Reason != wsdto.LeftByUser {
				t.Fatalf("%s: peer.left %+v", o.name, left)
			}
		}
		for _, u := range all {
			summary(u, count)
		}
		if count == 0 {
			var msg wsdto.MessageNewPayload
			for _, u := range all {
				u.expect(wsdto.TypeMessageNew, &msg)
				sys, err := msg.Message.System.AsSystemCallEnded()
				if err != nil || msg.Message.AuthorId != c.id || msg.Message.ChatId != group.Id || sys.DurationSec < 0 {
					t.Fatalf("%s: call_ended message %+v (%v)", u.name, msg.Message, err)
				}
				schematest.ValidateJSON(t, schemaMessage, mustJSON(t, msg.Message))
			}
		}
		c.ack(id)
	}
	leave(vera, "l1", 2, anna, boris)
	leave(boris, "l2", 1, anna)
	leave(anna, "l3", 0)
	for _, c := range all {
		c.quiet()
	}

	// Звонка больше нет: REST — call: null, повторный выход — not_found.
	anna.api(http.MethodGet, chatPath, nil, 200, schemaChat, &got)
	if got.Call != nil {
		t.Fatalf("Chat.call after end = %+v", got.Call)
	}
	anna.cmd(wsdto.TypeCallLeave, "l4", map[string]any{"call_id": callID})
	anna.expect(wsdto.TypeError, &e)
	if e.ID != "l4" || e.Code != wsdto.ErrNotFound {
		t.Fatalf("leave ended call: %+v", e)
	}
	var page dto.MessagePage
	anna.api(http.MethodGet, chatPath+"/messages", nil, 200, schemaPage, &page)
	last := page.Items[len(page.Items)-1]
	if _, err := last.System.AsSystemCallEnded(); err != nil || last.Kind != dto.MessageKindSystem {
		t.Fatalf("last message %+v", last)
	}
}

// rosterFunc — CallRoster из функции (сигнализация подставляется позже).
type rosterFunc func(ctx context.Context, chatID, userID int64)

func (f rosterFunc) RemoveUser(ctx context.Context, chatID, userID int64) { f(ctx, chatID, userID) }

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
