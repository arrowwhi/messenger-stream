//go:build integration

package http

import (
	"bytes"
	"context"
	"encoding/json"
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
	dcall "github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws"
	wsdto "github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
	"github.com/arrowwhi/messenger-stream/internal/usecase/ice"
)

// TestGuests_ThroughServer поднимает настоящий сервер с PostgreSQL в
// контейнере и проверяет путь гостя: пользователь в групповом звонке (вход —
// напрямую через хранилище комнат, сигнализация звонков — отдельный этап)
// создаёт ссылку по REST и получает call.guest_link по WebSocket; гость
// смотрит страницу входа, получает сессию, берёт ICE по Bearer и проходит
// guest.auth на /ws/guest. Токен гостя не попадает в лог.
func TestGuests_ThroughServer(t *testing.T) {
	testCtx, cancelTest := context.WithTimeout(context.Background(), wsTestOverallTimeout)
	defer cancelTest()

	// --- база, сервисы ---
	pool := startWSTestPostgres(testCtx, t)
	hasher, err := password.New(password.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	authSvc, err := auth.NewService(auth.Deps{
		Users:    postgres.NewUserRepo(pool),
		Sessions: postgres.NewSessionRepo(pool),
		Invites:  postgres.NewInviteRepo(pool),
		Tx:       postgres.NewTransactor(pool),
		Hasher:   hasher,
	})
	if err != nil {
		t.Fatal(err)
	}
	anna, err := authSvc.CreateUser(testCtx, "anna", "Анна", "", wsTestPassword)
	if err != nil {
		t.Fatalf("create anna: %v", err)
	}
	boris, err := authSvc.CreateUser(testCtx, "boris", "Борис", "", wsTestPassword)
	if err != nil {
		t.Fatalf("create boris: %v", err)
	}
	group, err := postgres.NewChatRepo(pool).CreateGroup(testCtx, anna.ID, "Поход", []int64{boris.ID})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}

	rooms := memory.NewCallStore()
	tokens := memory.NewGuestTokenStore()
	sessions, err := guest.NewSessions(guest.SessionsDeps{Rooms: rooms, Tokens: tokens})
	if err != nil {
		t.Fatal(err)
	}
	hub, err := ws.NewHub(ws.Deps{
		Auth:    authSvc,
		Members: postgres.NewChatMemberRepo(pool),
		Guests:  ws.GuestAuth(sessions),
	}, ws.HubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	addr := freeAddr(t)
	base := "http://" + addr
	guestSvc, err := guest.NewService(guest.Deps{
		Rooms: rooms, Tokens: tokens,
		Chats: postgres.NewChatRepo(pool), Members: postgres.NewChatMemberRepo(pool),
		Events: hub, PublicURL: base,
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

	logs := captureLogs(t)

	// --- сервер ---
	host, port, _ := net.SplitHostPort(addr)
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, DefaultTimeouts(wsTestShutdownTimeout), 0, health.New(), hub.Shutdown)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA:     handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		WS:      hub,
		WSGuest: hub.GuestHandler(),
		API: &APIDeps{
			Auth: authSvc, WSSessions: hub, ICE: iceSvc,
			Guests: middleware.GuestAuth(sessions), GuestLinks: guestSvc, GuestAccess: guestSvc,
		},
	})
	runCtx, stopServer := context.WithCancel(testCtx)
	runErr := make(chan error, 1)
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		runErr <- srv.Run(runCtx)
	}()
	t.Cleanup(func() {
		stopServer()
		select {
		case <-runDone:
		case <-time.After(wsTestShutdownTimeout + time.Second):
		}
	})
	waitHealthy(testCtx, t, base+"/healthz", runErr)

	// --- Анна на связи и в звонке группы ---
	annaToken := wsLogin(testCtx, t, base, "anna")
	annaWS := wsDial(testCtx, t, addr, annaToken)
	wsExpect(testCtx, t, annaWS, wsdto.TypeReady, new(json.RawMessage))
	// Первое соединение хаба получает id c1: место Анны занимает её вкладка,
	// и call.guest_link должен дойти до неё.
	if _, err := rooms.Join(dcall.JoinInput{
		ChatID: group.ID, Kind: dcall.KindGroup, Title: "Поход", Now: time.Now(), NewCallID: dcall.ID{0x7b, 0x6f},
		Peer: dcall.Peer{ID: "anna-peer-00000001", ConnID: "c1", UserID: anna.ID, Name: "Анна", MicAvailable: true},
	}); err != nil {
		t.Fatalf("join: %v", err)
	}

	// --- ссылка ---
	linkPath := "/api/chats/" + itoa(group.ID) + "/call/guest-link"
	status, body := guestRequest(testCtx, t, http.MethodPost, base+linkPath, base, annaToken, "", "")
	if status != http.StatusCreated {
		t.Fatalf("create link: %d %s", status, body)
	}
	var link struct {
		Token string `json:"token"`
		URL   string `json:"url"`
	}
	decodeInto(t, body, &link)
	if link.URL != base+"/g/"+link.Token {
		t.Errorf("link = %+v", link)
	}
	var linkEvent wsdto.CallGuestLinkPayload
	wsExpect(testCtx, t, annaWS, wsdto.TypeCallGuestLink, &linkEvent)
	if linkEvent.Link == nil || linkEvent.Link.Token != link.Token {
		t.Errorf("call.guest_link = %+v", linkEvent)
	}
	// Повтор — 200 с той же ссылкой.
	status, body = guestRequest(testCtx, t, http.MethodPost, base+linkPath, base, annaToken, "", "")
	if status != http.StatusOK || !strings.Contains(string(body), link.Token) {
		t.Fatalf("repeated create: %d %s", status, body)
	}

	// --- гость: страница входа, сессия ---
	status, body = guestRequest(testCtx, t, http.MethodGet, base+"/api/guest/"+link.Token, "", "", "", "")
	if status != http.StatusOK || !strings.Contains(string(body), `"chat_title":"Поход"`) || !strings.Contains(string(body), `"count":1`) {
		t.Fatalf("preview: %d %s", status, body)
	}
	status, body = guestRequest(testCtx, t, http.MethodPost, base+"/api/guest/"+link.Token+"/session", base, "", "", `{"name":"Катя"}`)
	if status != http.StatusCreated {
		t.Fatalf("session: %d %s", status, body)
	}
	var sess struct {
		GuestToken string `json:"guest_token"`
		Peer       struct {
			PeerID string `json:"peer_id"`
		} `json:"peer"`
	}
	decodeInto(t, body, &sess)

	// --- ICE по Bearer; другие операции — 401 ---
	status, body = guestRequest(testCtx, t, http.MethodGet, base+"/api/calls/ice", "", "", sess.GuestToken, "")
	if status != http.StatusOK || !strings.Contains(string(body), ":g-"+sess.Peer.PeerID) {
		t.Fatalf("guest ICE: %d %s", status, body)
	}
	if status, _ = guestRequest(testCtx, t, http.MethodGet, base+"/api/chats", "", "", sess.GuestToken, ""); status != http.StatusUnauthorized {
		t.Errorf("guest bearer on /api/chats: %d", status)
	}

	// --- guest.auth ---
	guestWS := guestDial(testCtx, t, addr)
	wsSend(testCtx, t, guestWS, `{"type":"guest.auth","payload":{"guest_token":"`+sess.GuestToken+`"}}`)
	var ready wsdto.ReadyPayload
	wsExpect(testCtx, t, guestWS, wsdto.TypeReady, &ready)
	if ready.Peer == nil || ready.Peer.PeerId != sess.Peer.PeerID || len(ready.Calls) != 1 {
		t.Fatalf("guest ready = %+v", ready)
	}
	// Неверный токен — 4401.
	bad := guestDial(testCtx, t, addr)
	wsSend(testCtx, t, bad, `{"type":"guest.auth","payload":{"guest_token":"not-a-token"}}`)
	if _, _, err := bad.Read(testCtx); websocket.CloseStatus(err) != wsdto.CloseUnauthorized {
		t.Fatalf("bad guest token: %v, want close 4401", err)
	}

	// --- отзыв: страница входа гаснет, событие с null ---
	if status, body = guestRequest(testCtx, t, http.MethodDelete, base+linkPath, base, annaToken, "", ""); status != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", status, body)
	}
	wsExpect(testCtx, t, annaWS, wsdto.TypeCallGuestLink, &linkEvent)
	if linkEvent.Link != nil {
		t.Errorf("call.guest_link after revoke = %+v", linkEvent)
	}
	if status, _ = guestRequest(testCtx, t, http.MethodGet, base+"/api/guest/"+link.Token, "", "", "", ""); status != http.StatusNotFound {
		t.Errorf("preview after revoke: %d", status)
	}

	stopServer()
	select {
	case <-runDone:
	case <-testCtx.Done():
		t.Fatal("server did not stop")
	}
	// Access-лог о WebSocket пишется при закрытии соединения: ждём записи обо
	// всех трёх, чтобы сервер не писал в лог после возврата os.Stdout.
	logs.waitForCount(testCtx, t, `"path":"/ws"`, 1)
	logs.waitForCount(testCtx, t, `"path":"/ws/guest"`, 2)
	if strings.Contains(logs.String(), sess.GuestToken) {
		t.Error("guest token leaked into the log")
	}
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
