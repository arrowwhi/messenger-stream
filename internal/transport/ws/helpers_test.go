package ws

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// Тесты поднимают httptest-сервер на loopback: апгрейд требует настоящего
// соединения, ResponseRecorder его не умеет. Таймауты хаба короткие.

const testTimeout = 10 * time.Second

// fakeAuth — сессии по токену. Токен с префиксом "renew-" продлевается.
type fakeAuth struct {
	mu       sync.Mutex
	sessions map[string]auth.Principal
	err      error
}

func newFakeAuth() *fakeAuth { return &fakeAuth{sessions: make(map[string]auth.Principal)} }

// add заводит сессию sessionID пользователя userID с токеном token.
func (a *fakeAuth) add(token string, userID, sessionID int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sessions[token] = auth.Principal{
		User:    user.User{ID: userID, Login: "u", Name: "U"},
		Session: user.Session{ID: sessionID, UserID: userID},
	}
}

func (a *fakeAuth) Authenticate(_ context.Context, token string) (auth.Principal, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return auth.Principal{}, false, a.err
	}
	p, ok := a.sessions[token]
	if !ok {
		return auth.Principal{}, false, user.ErrUnauthorized
	}
	return p, strings.HasPrefix(token, "renew-"), nil
}

// noMembers — MemberStore, у которого нет ни одного чата.
type noMembers struct{}

func (noMembers) IDs(context.Context, int64) ([]int64, error) {
	return nil, errors.New("no chats in test")
}

// testEvent — событие для проверки рассылки: в тестах хаб переводит его в
// chat.removed {chat_id}.
type testEvent struct{ chatID int64 }

func (testEvent) RealtimeEvent() {}

func testEventFrame(e realtime.Event) (dto.Type, any, error) {
	te, ok := e.(testEvent)
	if !ok {
		return "", nil, errors.New("unknown event")
	}
	return dto.TypeChatRemoved, dto.ChatRemovedPayload{ChatID: te.chatID}, nil
}

type testEnv struct {
	hub  *Hub
	auth *fakeAuth
	srv  *httptest.Server
	url  string // ws://…
}

// startHub поднимает хаб на httptest-сервере. deps.Auth по умолчанию —
// fakeAuth, Members — noMembers.
func startHub(t *testing.T, cfg HubConfig, deps Deps) *testEnv {
	t.Helper()
	fa := newFakeAuth()
	if deps.Auth == nil {
		deps.Auth = fa
	}
	if deps.Members == nil {
		deps.Members = noMembers{}
	}
	if cfg.CloseGrace == 0 {
		cfg.CloseGrace = 300 * time.Millisecond
	}
	h, err := NewHub(deps, cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.event = testEventFrame

	mux := http.NewServeMux()
	mux.Handle("/ws", h)
	mux.Handle("/ws/guest", h.GuestHandler())
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = h.Shutdown(ctx)
		srv.Close()
	})
	return &testEnv{hub: h, auth: fa, srv: srv, url: "ws" + strings.TrimPrefix(srv.URL, "http")}
}

func testCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	t.Cleanup(cancel)
	return ctx
}

// dialResult — итог попытки подключения: статус ответа (0 — нет ответа) и
// его заголовки.
type dialResult struct {
	status int
	header http.Header
}

// dialRaw открывает соединение; статус и заголовки ответа — и при ошибке.
func dialRaw(ctx context.Context, url, token string) (*websocket.Conn, dialResult, error) {
	opts := &websocket.DialOptions{}
	if token != "" {
		opts.HTTPHeader = http.Header{"Cookie": {middleware.SessionCookieName + "=" + token}}
	}
	c, resp, err := websocket.Dial(ctx, url, opts)
	var res dialResult
	if resp != nil {
		res = dialResult{status: resp.StatusCode, header: resp.Header}
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}
	return c, res, err
}

// dial открывает соединение и проверяет, что апгрейд удался.
func dial(ctx context.Context, t *testing.T, url, token string) *websocket.Conn {
	t.Helper()
	c, res, err := dialRaw(ctx, url, token)
	if err != nil {
		t.Fatalf("dial %s: status %d: %v", url, res.status, err)
	}
	c.SetReadLimit(1 << 20)
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

// dialStatus — статус отказа до апгрейда (0 — апгрейд удался).
func dialStatus(ctx context.Context, t *testing.T, url, token string) int {
	t.Helper()
	c, res, err := dialRaw(ctx, url, token)
	if err == nil {
		_ = c.CloseNow()
		return 0
	}
	if res.status == 0 {
		t.Fatalf("dial %s: no response: %v", url, err)
	}
	return res.status
}

// frame — разобранный кадр сервера.
type frame struct {
	Type    dto.Type        `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

func readFrame(ctx context.Context, t *testing.T, c *websocket.Conn) frame {
	t.Helper()
	typ, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read frame: %v", err)
	}
	if typ != websocket.MessageText {
		t.Fatalf("frame type %v, want text", typ)
	}
	var f frame
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("frame %q: %v", data, err)
	}
	return f
}

// expect читает кадр и проверяет тип; нагрузку разбирает в out (если не nil).
func expect(ctx context.Context, t *testing.T, c *websocket.Conn, want dto.Type, out any) {
	t.Helper()
	f := readFrame(ctx, t, c)
	if f.Type != want {
		t.Fatalf("frame %s %s, want %s", f.Type, f.Payload, want)
	}
	if out != nil {
		if err := json.Unmarshal(f.Payload, out); err != nil {
			t.Fatalf("payload %s: %v", f.Payload, err)
		}
	}
}

// expectError читает кадр error и проверяет id и код.
func expectError(ctx context.Context, t *testing.T, c *websocket.Conn, id string, code dto.ErrorCode) {
	t.Helper()
	var p dto.ErrorPayload
	expect(ctx, t, c, dto.TypeError, &p)
	if p.ID != id || p.Code != code || p.Message == "" {
		t.Fatalf("error %+v, want id %q code %s and a message", p, id, code)
	}
}

// expectAck читает кадр ack с id.
func expectAck(ctx context.Context, t *testing.T, c *websocket.Conn, id string) dto.AckPayload {
	t.Helper()
	var p dto.AckPayload
	expect(ctx, t, c, dto.TypeAck, &p)
	if p.ID != id {
		t.Fatalf("ack id %q, want %q", p.ID, id)
	}
	return p
}

// expectClose читает до закрытия и проверяет код.
func expectClose(ctx context.Context, t *testing.T, c *websocket.Conn, code websocket.StatusCode) {
	t.Helper()
	for {
		_, _, err := c.Read(ctx)
		if err == nil {
			continue
		}
		if got := websocket.CloseStatus(err); got != code {
			t.Fatalf("close status %d (err %v), want %d", got, err, code)
		}
		return
	}
}

func send(ctx context.Context, t *testing.T, c *websocket.Conn, raw string) {
	t.Helper()
	if err := c.Write(ctx, websocket.MessageText, []byte(raw)); err != nil {
		t.Fatalf("write %q: %v", raw, err)
	}
}

// connectUser открывает соединение пользователя и дочитывает ready.
func (e *testEnv) connectUser(ctx context.Context, t *testing.T, token string, userID, sessionID int64) *websocket.Conn {
	t.Helper()
	e.auth.add(token, userID, sessionID)
	c := dial(ctx, t, e.url+"/ws", token)
	var ready dto.ReadyPayload
	expect(ctx, t, c, dto.TypeReady, &ready)
	if ready.UserID == nil || *ready.UserID != userID {
		t.Fatalf("ready user_id %v, want %d", ready.UserID, userID)
	}
	return c
}

// connIDs — соединения пользователя в реестре.
func (h *Hub) connIDs(userID int64) []realtime.ConnID {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ids := make([]realtime.ConnID, 0, len(h.byUser[userID]))
	for _, c := range h.byUser[userID] {
		ids = append(ids, c.id)
	}
	return ids
}

// connCount — зарегистрированные соединения.
func (h *Hub) connCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.conns)
}

// waitFor ждёт условия, опрашивая его.
func waitFor(ctx context.Context, t *testing.T, what string, cond func() bool) {
	t.Helper()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for !cond() {
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		case <-tick.C:
		}
	}
}
