package ws

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

func TestHub_ReadyPingPong(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	c := env.connectUser(ctx, t, "tok", 7, 70)

	send(ctx, t, c, `{"type":"ping","payload":{}}`)
	expect(ctx, t, c, dto.TypePong, nil)

	send(ctx, t, c, `{"type":"ping","id":"p-1","payload":{}}`)
	expect(ctx, t, c, dto.TypePong, nil)
	expectAck(ctx, t, c, "p-1")

	// Без id ack не шлётся: следующий кадр — ответ на следующую команду.
	send(ctx, t, c, `{"type":"ping","payload":{}}`)
	send(ctx, t, c, `{"type":"ping","id":"p-2","payload":{}}`)
	expect(ctx, t, c, dto.TypePong, nil)
	expect(ctx, t, c, dto.TypePong, nil)
	expectAck(ctx, t, c, "p-2")
}

func TestHub_NoSessionCloses4401(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})

	for _, token := range []string{"", "unknown"} {
		c := dial(ctx, t, env.url+"/ws", token)
		expectClose(ctx, t, c, dto.CloseUnauthorized)
	}
}

func TestHub_AuthErrorIs500(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	env.auth.err = errors.New("db is down")

	if status := dialStatus(ctx, t, env.url+"/ws", "tok"); status != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", status)
	}
}

func TestHub_RenewedSessionSetsCookie(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{Cookies: middleware.Cookies{Secure: true}})
	env.auth.add("renew-tok", 1, 10)

	c, res, err := dialRaw(ctx, env.url+"/ws", "renew-tok")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseNow() }()
	got := res.header.Get("Set-Cookie")
	if want := (middleware.Cookies{Secure: true}).Session("renew-tok"); got != want {
		t.Errorf("Set-Cookie %q, want %q", got, want)
	}
}

func TestHub_RegistryAndPublish(t *testing.T) {
	ctx := testCtx(t)

	var (
		mu    sync.Mutex
		gone  []Client
		goneC = make(chan struct{}, 8)
	)
	env := startHub(t, HubConfig{}, Deps{})
	env.hub.OnDisconnect(func(_ context.Context, c Client) {
		// Соединение уже удалено из реестра.
		if env.hub.lookup(c.ConnID) != nil {
			t.Error("OnDisconnect: connection is still registered")
		}
		mu.Lock()
		gone = append(gone, c)
		mu.Unlock()
		goneC <- struct{}{}
	})

	a1 := env.connectUser(ctx, t, "a1", 1, 11)
	a2 := env.connectUser(ctx, t, "a2", 1, 12)
	b := env.connectUser(ctx, t, "b", 2, 21)
	if ids := env.hub.connIDs(1); len(ids) != 2 {
		t.Fatalf("user 1 has %d connections, want 2", len(ids))
	}

	checkRemoved := func(c *websocket.Conn, chatID int64) {
		t.Helper()
		var p dto.ChatRemovedPayload
		expect(ctx, t, c, dto.TypeChatRemoved, &p)
		if p.ChatID != chatID {
			t.Fatalf("chat_id %d, want %d", p.ChatID, chatID)
		}
	}

	env.hub.ToUser(ctx, 1, testEvent{chatID: 1})
	checkRemoved(a1, 1)
	checkRemoved(a2, 1)

	env.hub.ToUsers(ctx, []int64{1, 2, 3}, testEvent{chatID: 2})
	checkRemoved(a1, 2)
	checkRemoved(a2, 2)
	checkRemoved(b, 2)

	bID := env.hub.connIDs(2)[0]
	env.hub.ToConn(ctx, bID, testEvent{chatID: 3})
	checkRemoved(b, 3)

	env.hub.ToConns(ctx, []realtime.ConnID{"missing", bID}, testEvent{chatID: 4})
	checkRemoved(b, 4)

	// Всем соединениям пользователя, кроме одного: исключённое получает
	// только следующее событие.
	env.hub.ToUserExcept(ctx, 1, env.hub.connIDs(1)[0], testEvent{chatID: 7})
	env.hub.ToUser(ctx, 1, testEvent{chatID: 8})
	got := map[int64]int{}
	for _, c := range []*websocket.Conn{a1, a2} {
		var p dto.ChatRemovedPayload
		expect(ctx, t, c, dto.TypeChatRemoved, &p)
		got[p.ChatID]++
		if p.ChatID == 7 {
			checkRemoved(c, 8)
		}
	}
	if got[7] != 1 || got[8] != 1 {
		t.Fatalf("ToUserExcept: first frames %v, want one 7 and one 8", got)
	}

	// Событие без кадра не уходит никому; следующее приходит как обычно.
	env.hub.ToUsers(ctx, []int64{1, 2}, unknownEvent{})
	env.hub.ToUser(ctx, 2, testEvent{chatID: 5})
	checkRemoved(b, 5)

	// Отключение: соединение пропадает из реестра, OnDisconnect вызван.
	if err := a2.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatalf("close a2: %v", err)
	}
	select {
	case <-goneC:
	case <-ctx.Done():
		t.Fatal("OnDisconnect was not called")
	}
	mu.Lock()
	if len(gone) != 1 || gone[0].UserID != 1 || gone[0].SessionID != 12 || gone[0].Guest != nil {
		t.Errorf("OnDisconnect clients %+v, want user 1 session 12", gone)
	}
	mu.Unlock()
	if n := len(env.hub.connIDs(1)); n != 1 {
		t.Errorf("user 1 has %d connections after close, want 1", n)
	}

	// Оставшееся соединение user 1 получает события.
	env.hub.ToUser(ctx, 1, testEvent{chatID: 6})
	checkRemoved(a1, 6)
}

type unknownEvent struct{}

func (unknownEvent) RealtimeEvent() {}

func TestHub_CommandsAckAndErrors(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	callID := dto.UUID{1, 2, 3}
	env.hub.Handle("test.ok", func(context.Context, Client, json.RawMessage) (Ack, error) {
		return Ack{CallID: &callID}, nil
	})
	env.hub.Handle("test.forbidden", func(context.Context, Client, json.RawMessage) (Ack, error) {
		return Ack{}, chat.ErrNotMember
	})
	env.hub.Handle("test.internal", func(context.Context, Client, json.RawMessage) (Ack, error) {
		return Ack{}, errors.New("boom")
	})
	type strict struct {
		N int `json:"n"`
	}
	env.hub.Handle("test.decode", func(_ context.Context, _ Client, raw json.RawMessage) (Ack, error) {
		_, err := DecodePayload[strict](raw)
		return Ack{}, err
	})
	c := env.connectUser(ctx, t, "tok", 1, 10)

	send(ctx, t, c, `{"type":"test.ok","id":"a","payload":{}}`)
	if ack := expectAck(ctx, t, c, "a"); ack.CallID == nil || *ack.CallID != callID {
		t.Errorf("ack call_id %v, want %v", ack.CallID, callID)
	}

	send(ctx, t, c, `{"type":"test.forbidden","id":"b","payload":{}}`)
	expectError(ctx, t, c, "b", dto.ErrForbidden)
	send(ctx, t, c, `{"type":"test.forbidden","payload":{}}`)
	expectError(ctx, t, c, "", dto.ErrForbidden)
	send(ctx, t, c, `{"type":"test.internal","id":"c","payload":{}}`)
	expectError(ctx, t, c, "c", dto.ErrInternal)
	send(ctx, t, c, `{"type":"test.decode","id":"d","payload":{"n":1,"extra":2}}`)
	expectError(ctx, t, c, "d", dto.ErrBadRequest)

	// Кадры не по схеме: bad_request, соединение живо.
	long := strings.Repeat("x", 65)
	cases := []struct{ raw, id string }{
		{`{"type":"nope","id":"e","payload":{}}`, "e"},
		{`{"type":"nope","payload":{}}`, ""},
		{`not json`, ""},
		{`{"type":"ping","id":"f"}`, "f"},
		{`{"type":"ping","id":"g","payload":null}`, "g"},
		{`{"type":"ping","id":"h","payload":{},"extra":1}`, ""},
		{`{"type":"ping","id":"` + long + `","payload":{}}`, ""},
		{`{"type":"ping","id":"","payload":{}}`, ""},
		{`{"type":"","id":"i","payload":{}}`, "i"},
		{`{"type":"ping","id":"j","payload":{"x":1}}`, "j"},
	}
	for _, tc := range cases {
		send(ctx, t, c, tc.raw)
		expectError(ctx, t, c, tc.id, dto.ErrBadRequest)
	}
	if err := c.Write(ctx, websocket.MessageBinary, []byte(`{"type":"ping","payload":{}}`)); err != nil {
		t.Fatal(err)
	}
	expectError(ctx, t, c, "", dto.ErrBadRequest)

	send(ctx, t, c, `{"type":"ping","payload":{}}`)
	expect(ctx, t, c, dto.TypePong, nil)
}

func TestHub_HandleAfterStartPanics(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	env.connectUser(ctx, t, "tok", 1, 10)

	defer func() {
		if recover() == nil {
			t.Error("Handle after start did not panic")
		}
	}()
	env.hub.Handle("late", nil)
}

func TestHub_IdleTimeout(t *testing.T) {
	ctx := testCtx(t)
	const idle = 300 * time.Millisecond
	env := startHub(t, HubConfig{IdleTimeout: idle}, Deps{})
	c := env.connectUser(ctx, t, "tok", 1, 10)

	// Пинги чаще простоя держат соединение.
	for range 3 {
		time.Sleep(idle / 2)
		send(ctx, t, c, `{"type":"ping","payload":{}}`)
		expect(ctx, t, c, dto.TypePong, nil)
	}

	start := time.Now()
	expectClose(ctx, t, c, websocket.StatusPolicyViolation)
	if took := time.Since(start); took < idle/2 {
		t.Errorf("closed after %s, want about %s of silence", took, idle)
	}
}

func TestHub_FrameTooBig(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{MaxFrameBytes: 1024}, Deps{})
	c := env.connectUser(ctx, t, "tok", 1, 10)

	big := `{"type":"ping","payload":{},"pad":"` + strings.Repeat("x", 2048) + `"}`
	_ = c.Write(ctx, websocket.MessageText, []byte(big))
	expectClose(ctx, t, c, websocket.StatusMessageTooBig)
}

func TestHub_RateLimit(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{RateLimit: 0.001, RateBurst: 2, StrikeLimit: 3, StrikeWindow: time.Minute}, Deps{})
	c := env.connectUser(ctx, t, "tok", 1, 10)

	for _, id := range []string{"r0", "r1", "r2", "r3"} {
		send(ctx, t, c, `{"type":"ping","id":"`+id+`","payload":{}}`)
	}
	expect(ctx, t, c, dto.TypePong, nil)
	expectAck(ctx, t, c, "r0")
	expect(ctx, t, c, dto.TypePong, nil)
	expectAck(ctx, t, c, "r1")
	expectError(ctx, t, c, "r2", dto.ErrRateLimited)
	expectError(ctx, t, c, "r3", dto.ErrRateLimited)
	// Третий отказ подряд — закрытие (очередь при этом сбрасывается).
	send(ctx, t, c, `{"type":"ping","id":"r4","payload":{}}`)
	expectClose(ctx, t, c, dto.CloseRateLimited)
}

func TestHub_ConnectionLimits(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{MaxConns: 4, MaxConnsPerUser: 2, MaxPendingGuests: 1}, Deps{})

	env.connectUser(ctx, t, "a1", 1, 11)
	env.connectUser(ctx, t, "a2", 1, 12)
	if status := dialStatus(ctx, t, env.url+"/ws", "a1"); status != http.StatusTooManyRequests {
		t.Errorf("third connection of a user: status %d, want 429", status)
	}

	// Гость до guest.auth занимает место ждущих: второй — 503.
	g := dial(ctx, t, env.url+"/ws/guest", "")
	if status := dialStatus(ctx, t, env.url+"/ws/guest", ""); status != http.StatusServiceUnavailable {
		t.Errorf("second pending guest: status %d, want 503", status)
	}

	// Четвёртое место — последнее; дальше 503, в том числе без сессии.
	env.connectUser(ctx, t, "b", 2, 21)
	env.auth.add("c", 3, 31)
	if status := dialStatus(ctx, t, env.url+"/ws", "c"); status != http.StatusServiceUnavailable {
		t.Errorf("over MaxConns: status %d, want 503", status)
	}
	if status := dialStatus(ctx, t, env.url+"/ws", ""); status != http.StatusServiceUnavailable {
		t.Errorf("over MaxConns without session: status %d, want 503", status)
	}

	// Место освобождается после закрытия.
	_ = g.CloseNow()
	waitFor(ctx, t, "slot release", func() bool {
		env.hub.mu.RLock()
		defer env.hub.mu.RUnlock()
		return env.hub.total == 3
	})
	env.connectUser(ctx, t, "c", 3, 31)
}

func TestHub_CloseSession(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	s1a := env.connectUser(ctx, t, "s1a", 1, 11)
	s1b := env.connectUser(ctx, t, "s1b", 1, 11)
	s2 := env.connectUser(ctx, t, "s2", 1, 12)

	env.hub.CloseSession(11)
	expectClose(ctx, t, s1a, dto.CloseUnauthorized)
	expectClose(ctx, t, s1b, dto.CloseUnauthorized)

	send(ctx, t, s2, `{"type":"ping","payload":{}}`)
	expect(ctx, t, s2, dto.TypePong, nil)
}

func TestHub_CloseConn(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	c := env.connectUser(ctx, t, "tok", 1, 10)

	env.hub.CloseConn(env.hub.connIDs(1)[0], 4000, "test")
	expectClose(ctx, t, c, 4000)
	env.hub.CloseConn(realtime.ConnID("missing"), 4000, "test") // ничего не делает
}

func TestHub_QueueOverflowClosesOnlySlowConnection(t *testing.T) {
	tests := []struct {
		name string
		cfg  HubConfig
	}{
		{"frames", HubConfig{QueueFrames: 8, QueueBytes: 1 << 30}},
		{"bytes", HubConfig{QueueFrames: 1 << 20, QueueBytes: 128 << 10}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := testCtx(t)
			tc.cfg.WriteTimeout = 5 * time.Second
			env := startHub(t, tc.cfg, Deps{})
			fast := env.connectUser(ctx, t, "fast", 1, 10)
			env.connectUser(ctx, t, "slow", 2, 20) // дальше не читает
			slow := env.hub.lookup(env.hub.connIDs(2)[0])

			var received atomic.Int64
			go func() {
				for {
					if _, _, err := fast.Read(ctx); err != nil {
						return
					}
					received.Add(1)
				}
			}()

			// Медленный не читает: буферы сокета заполняются, его писатель
			// встаёт, очередь переполняется. Быстрый читает всё; следующий
			// кадр уходит, когда быстрый прочёл предыдущий, — так его очередь
			// не растёт при любой загрузке машины.
			frame, err := dto.Encode(dto.TypeChatRemoved, map[string]any{"chat_id": 1, "pad": strings.Repeat("x", 16<<10)})
			if err != nil {
				t.Fatal(err)
			}
			var sent int64
			for len(env.hub.connIDs(2)) > 0 {
				if sent > 50000 {
					t.Fatal("slow connection was not closed")
				}
				env.hub.sendUsers([]int64{1, 2}, frame)
				sent++
				waitFor(ctx, t, "fast client to read the frame", func() bool { return received.Load() == sent })
			}

			if code := slow.sentCode(); code != websocket.StatusPolicyViolation {
				t.Errorf("slow connection close code %d, want 1008", code)
			}
			if len(env.hub.connIDs(1)) != 1 {
				t.Error("fast connection was closed")
			}
		})
	}
}

func TestHub_ShutdownGoingAwayAndRejectsNew(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	c := env.connectUser(ctx, t, "tok", 1, 10)

	readErr := make(chan error, 1)
	go func() {
		for {
			if _, _, err := c.Read(ctx); err != nil {
				readErr <- err
				return
			}
		}
	}()

	if err := env.hub.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if code := websocket.CloseStatus(<-readErr); code != websocket.StatusGoingAway {
		t.Errorf("close status %d, want 1001", code)
	}
	if status := dialStatus(ctx, t, env.url+"/ws", "tok"); status != http.StatusServiceUnavailable {
		t.Errorf("dial after Shutdown: status %d, want 503", status)
	}
	if status := dialStatus(ctx, t, env.url+"/ws/guest", ""); status != http.StatusServiceUnavailable {
		t.Errorf("guest dial after Shutdown: status %d, want 503", status)
	}
}

// Клиент, который после апгрейда ничего не читает и не отвечает на кадр
// закрытия: Shutdown всё равно возвращает nil в пределах срока, а
// обработчики выходят.
func TestHub_ShutdownInTimeWithSilentClient(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{CloseGrace: 5 * time.Second}, Deps{})
	env.auth.add("tok", 1, 10)
	dial(ctx, t, env.url+"/ws", "tok") // ready не читаем
	dial(ctx, t, env.url+"/ws/guest", "")
	waitFor(ctx, t, "registration", func() bool { return env.hub.connCount() == 1 })

	const deadline = 600 * time.Millisecond
	shutdownCtx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()

	start := time.Now()
	err := env.hub.Shutdown(shutdownCtx)
	took := time.Since(start)
	if err != nil {
		t.Errorf("Shutdown with a silent client: %v, want nil", err)
	}
	if took > deadline {
		t.Errorf("Shutdown took %s, want under %s", took, deadline)
	}
	if n := env.hub.connCount(); n != 0 {
		t.Errorf("%d connections left after Shutdown", n)
	}
}

func TestHub_Typing(t *testing.T) {
	ctx := testCtx(t)
	members := &fakeMembers{chats: map[int64][]int64{10: {1, 2, 3}, 20: {2, 3}}}
	env := startHub(t, HubConfig{TypingInterval: time.Hour}, Deps{Members: members})
	author := env.connectUser(ctx, t, "a", 1, 11)
	authorTab := env.connectUser(ctx, t, "a2", 1, 12)
	peer := env.connectUser(ctx, t, "b", 2, 21)
	peerTab := env.connectUser(ctx, t, "b2", 2, 22)
	other := env.connectUser(ctx, t, "c", 3, 31)
	outsider := env.connectUser(ctx, t, "d", 4, 41)

	send(ctx, t, author, `{"type":"typing","id":"t1","payload":{"chat_id":10}}`)
	expectAck(ctx, t, author, "t1")
	for _, c := range []*websocket.Conn{peer, peerTab, other} {
		var p dto.ChatTypingPayload
		expect(ctx, t, c, dto.TypeChatTyping, &p)
		if p.ChatID != 10 || p.UserID != 1 {
			t.Errorf("chat.typing %+v, want chat 10 user 1", p)
		}
	}

	// Повтор в тот же чат чаще TypingInterval: ack без рассылки и без запроса.
	send(ctx, t, author, `{"type":"typing","id":"t2","payload":{"chat_id":10}}`)
	expectAck(ctx, t, author, "t2")
	if n := members.callCount(); n != 1 {
		t.Errorf("IDs called %d times, want 1 (throttled)", n)
	}

	// Не участник — forbidden, нет чата — not_found, кривой chat_id — bad_request.
	send(ctx, t, author, `{"type":"typing","id":"t3","payload":{"chat_id":20}}`)
	expectError(ctx, t, author, "t3", dto.ErrForbidden)
	send(ctx, t, author, `{"type":"typing","id":"t4","payload":{"chat_id":99}}`)
	expectError(ctx, t, author, "t4", dto.ErrNotFound)
	send(ctx, t, author, `{"type":"typing","id":"t5","payload":{"chat_id":0}}`)
	expectError(ctx, t, author, "t5", dto.ErrBadRequest)
	send(ctx, t, author, `{"type":"typing","id":"t6","payload":{}}`)
	expectError(ctx, t, author, "t6", dto.ErrBadRequest)

	// Ни другая вкладка автора, ни посторонний chat.typing не получили:
	// первым у них будет pong.
	for _, c := range []*websocket.Conn{authorTab, outsider} {
		send(ctx, t, c, `{"type":"ping","payload":{}}`)
		expect(ctx, t, c, dto.TypePong, nil)
	}
}

// fakeMembers — участники чатов в памяти; считает вызовы IDs.
type fakeMembers struct {
	mu    sync.Mutex
	chats map[int64][]int64
	calls int
}

func (m *fakeMembers) IDs(_ context.Context, chatID int64) ([]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls++
	ids, ok := m.chats[chatID]
	if !ok {
		return nil, chat.ErrChatNotFound
	}
	return slices.Clone(ids), nil
}

func (m *fakeMembers) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// Гонка выхода и подключения: соединение, прошедшее Authenticate до выхода,
// но зарегистрированное после CloseSession, закрывается кодом 4401.
func TestHub_CloseSessionBeforeRegistration(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	// Сессия ещё «действительна» для Authenticate (как между проверкой
	// сессии и регистрацией), но хаб уже закрыл её.
	env.auth.add("late", 1, 55)
	env.hub.CloseSession(55)

	c := dial(ctx, t, env.url+"/ws", "late")
	expectClose(ctx, t, c, dto.CloseUnauthorized)
	if n := env.hub.connCount(); n != 0 {
		t.Errorf("%d connections registered, want 0", n)
	}

	// Другие сессии того же пользователя подключаются как обычно.
	env.connectUser(ctx, t, "other", 1, 56)
}

func TestHub_ClosedSessionsBounded(t *testing.T) {
	env := startHub(t, HubConfig{}, Deps{})
	for i := range int64(3 * maxClosedSessions) {
		env.hub.CloseSession(i)
	}
	env.hub.mu.RLock()
	n := len(env.hub.closedSessions)
	env.hub.mu.RUnlock()
	if n > maxClosedSessions {
		t.Errorf("%d closed sessions remembered, want at most %d", n, maxClosedSessions)
	}
}

// Shutdown сначала даёт очередям дойти до клиента и только потом шлёт 1001:
// кадры, поставленные в очередь перед остановкой, не теряются.
func TestHub_ShutdownDrainsQueues(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{
		QueueFrames: 1 << 20, QueueBytes: 1 << 30, CloseGrace: 4 * time.Second, WriteTimeout: 5 * time.Second,
	}, Deps{})
	c := env.connectUser(ctx, t, "tok", 1, 10) // пока не читает
	sc := env.hub.lookup(env.hub.connIDs(1)[0])

	frame, err := dto.Encode(dto.TypeChatRemoved, map[string]any{"chat_id": 1, "pad": strings.Repeat("x", 16<<10)})
	if err != nil {
		t.Fatal(err)
	}
	// Буферы сокета заполняются, писатель встаёт, в очереди копятся кадры.
	sent := 0
	for sc.queueLen() < 5 {
		if sent > 20000 {
			t.Fatal("queue does not grow")
		}
		env.hub.sendUsers([]int64{1}, frame)
		sent++
	}

	done := make(chan error, 1)
	go func() { done <- env.hub.Shutdown(ctx) }()

	got := 0
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			if code := websocket.CloseStatus(err); code != websocket.StatusGoingAway {
				t.Fatalf("read: %v, want close 1001", err)
			}
			break
		}
		if strings.Contains(string(data), `"chat.removed"`) {
			got++
		}
	}
	if got != sent {
		t.Errorf("received %d of %d queued frames before 1001", got, sent)
	}
	if err := <-done; err != nil {
		t.Errorf("Shutdown: %v", err)
	}
}

// offer оставляет запас в очереди: всплеск кадров, который пришёл бы через
// offer, получает отказ, а очередь и соединение остаются целы.
func TestConn_OfferKeepsHeadroom(t *testing.T) {
	tests := []struct {
		name     string
		cfg      HubConfig
		frame    int
		accepted int
	}{
		{"frames", HubConfig{QueueFrames: 8, QueueBytes: 1 << 30}, 10, 6},
		{"bytes", HubConfig{QueueFrames: 1 << 20, QueueBytes: 400}, 100, 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := &conn{hub: &Hub{cfg: tc.cfg}, wake: make(chan struct{}, 1)}
			frame := make([]byte, tc.frame)
			n := 0
			for c.offer(frame) {
				n++
				if n > 1000 {
					t.Fatal("offer never refuses")
				}
			}
			if n != tc.accepted {
				t.Errorf("accepted %d frames, want %d", n, tc.accepted)
			}
			if c.isClosing() {
				t.Error("refused offer must not close the connection")
			}
			// Запас остаётся для обычных кадров.
			c.enqueue(frame)
			if c.isClosing() || c.queueLen() != n+1 {
				t.Errorf("enqueue after refusal: closing %v, len %d", c.isClosing(), c.queueLen())
			}
		})
	}

	// Одиночный кадр больше запаса в пустую очередь проходит.
	c := &conn{hub: &Hub{cfg: HubConfig{QueueFrames: 8, QueueBytes: 100}}, wake: make(chan struct{}, 1)}
	if !c.offer(make([]byte, 1000)) {
		t.Error("a large frame into an empty queue must be accepted")
	}
}
