package ws

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// fakeSessions — SessionChecker: действующие сессии — множество active;
// failOn — номер вызова (с 1), который вернёт ошибку. Запоминает пакеты и
// требует срок у контекста запроса.
type fakeSessions struct {
	mu      sync.Mutex
	active  map[int64]bool
	failOn  int
	calls   int
	batches [][]int64
}

func newFakeSessions(active ...int64) *fakeSessions {
	f := &fakeSessions{active: make(map[int64]bool)}
	for _, id := range active {
		f.active[id] = true
	}
	return f
}

func (f *fakeSessions) revoke(id int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.active, id)
}

func (f *fakeSessions) seen() [][]int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.batches)
}

func (f *fakeSessions) ActiveSessions(ctx context.Context, ids []int64) ([]int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.batches = append(f.batches, slices.Clone(ids))
	if _, ok := ctx.Deadline(); !ok {
		return nil, errors.New("query without deadline")
	}
	if f.calls == f.failOn {
		return nil, errors.New("db is down")
	}
	var out []int64
	for _, id := range ids {
		if f.active[id] {
			out = append(out, id)
		}
	}
	return out, nil
}

// expectAlive — соединение живо: ping → pong.
func expectAlive(ctx context.Context, t *testing.T, c *websocket.Conn) {
	t.Helper()
	send(ctx, t, c, `{"type":"ping","payload":{}}`)
	expect(ctx, t, c, dto.TypePong, nil)
}

// Исчезнувшая сессия закрывает все свои соединения кодом 4401; другие сессии
// того же пользователя, чужие сессии и гости остаются. Id сессий уходят без
// повторов и без гостей.
func TestHub_SessionCheckClosesVanished(t *testing.T) {
	ctx := testCtx(t)
	sessions := newFakeSessions(12, 21)
	guests := NewMockGuestAuthenticator(gomock.NewController(t))
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "g").Return(testGuest("g1"), nil)
	env := startHub(t, HubConfig{}, Deps{Sessions: sessions, Guests: guests})

	s11a := env.connectUser(ctx, t, "s11a", 1, 11)
	s11b := env.connectUser(ctx, t, "s11b", 1, 11)
	s12 := env.connectUser(ctx, t, "s12", 1, 12)
	s21 := env.connectUser(ctx, t, "s21", 2, 21)
	g := dial(ctx, t, env.url+"/ws/guest", "")
	send(ctx, t, g, `{"type":"guest.auth","payload":{"guest_token":"g"}}`)
	expect(ctx, t, g, dto.TypeReady, nil)
	waitFor(ctx, t, "guest registered", func() bool { return env.hub.connCount() == 5 })

	closed, err := env.hub.checkSessions(ctx)
	if err != nil || closed != 1 {
		t.Fatalf("checkSessions = %d, %v; want 1, nil", closed, err)
	}
	if got := sessions.seen(); len(got) != 1 || !slices.Equal(got[0], []int64{11, 12, 21}) {
		t.Fatalf("batches %v, want [[11 12 21]]", got)
	}
	expectClose(ctx, t, s11a, dto.CloseUnauthorized)
	expectClose(ctx, t, s11b, dto.CloseUnauthorized)
	expectAlive(ctx, t, s12)
	expectAlive(ctx, t, s21)
	expectAlive(ctx, t, g)
}

// Ошибка хранилища ничего не закрывает.
func TestHub_SessionCheckErrorKeepsConns(t *testing.T) {
	ctx := testCtx(t)
	sessions := newFakeSessions()
	sessions.failOn = 1
	env := startHub(t, HubConfig{}, Deps{Sessions: sessions})
	c := env.connectUser(ctx, t, "tok", 1, 10)

	closed, err := env.hub.checkSessions(ctx)
	if err == nil || closed != 0 {
		t.Fatalf("checkSessions = %d, %v; want 0 and an error", closed, err)
	}
	expectAlive(ctx, t, c)
}

// Пакеты по SessionCheckBatch; ошибка пакета прерывает проход: закрыты только
// сессии уже сверенных пакетов.
func TestHub_SessionCheckBatches(t *testing.T) {
	ctx := testCtx(t)
	sessions := newFakeSessions(4) // 1, 2, 3, 5 исчезли
	sessions.failOn = 2
	env := startHub(t, HubConfig{SessionCheckBatch: 2}, Deps{Sessions: sessions})
	conns := make(map[int64]*websocket.Conn)
	for id := int64(1); id <= 5; id++ {
		conns[id] = env.connectUser(ctx, t, "tok"+string(rune('0'+id)), id, id)
	}

	closed, err := env.hub.checkSessions(ctx)
	if err == nil || closed != 2 {
		t.Fatalf("checkSessions = %d, %v; want 2 and an error", closed, err)
	}
	if got := sessions.seen(); len(got) != 2 || !slices.Equal(got[0], []int64{1, 2}) || !slices.Equal(got[1], []int64{3, 4}) {
		t.Fatalf("batches %v, want [[1 2] [3 4]]", got)
	}
	expectClose(ctx, t, conns[1], dto.CloseUnauthorized)
	expectClose(ctx, t, conns[2], dto.CloseUnauthorized)
	for _, id := range []int64{3, 4, 5} {
		expectAlive(ctx, t, conns[id])
	}

	// Следующий проход сверяет все оставшиеся.
	closed, err = env.hub.checkSessions(ctx)
	if err != nil || closed != 2 {
		t.Fatalf("second pass = %d, %v; want 2, nil", closed, err)
	}
	expectClose(ctx, t, conns[3], dto.CloseUnauthorized)
	expectClose(ctx, t, conns[5], dto.CloseUnauthorized)
	expectAlive(ctx, t, conns[4])
}

// Цикл по тикеру: сессия, исчезнувшая в хранилище, закрывается без внешнего
// вызова; отмена контекста останавливает цикл.
func TestHub_RunSessionCheck(t *testing.T) {
	ctx := testCtx(t)
	sessions := newFakeSessions(10, 20)
	env := startHub(t, HubConfig{SessionCheckInterval: 30 * time.Millisecond}, Deps{Sessions: sessions})
	gone := env.connectUser(ctx, t, "gone", 1, 10)
	kept := env.connectUser(ctx, t, "kept", 2, 20)

	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		env.hub.RunSessionCheck(runCtx)
	}()

	waitFor(ctx, t, "first check", func() bool { return len(sessions.seen()) > 0 })
	expectAlive(ctx, t, gone)
	sessions.revoke(10)
	expectClose(ctx, t, gone, dto.CloseUnauthorized)
	expectAlive(ctx, t, kept)

	stop()
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("RunSessionCheck did not stop")
	}
}

// Без SessionChecker цикл сразу возвращается.
func TestHub_RunSessionCheckDisabled(t *testing.T) {
	env := startHub(t, HubConfig{SessionCheckInterval: time.Millisecond}, Deps{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		env.hub.RunSessionCheck(context.Background())
	}()
	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal("RunSessionCheck without Sessions did not return")
	}
}
