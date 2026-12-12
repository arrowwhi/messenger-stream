package presence

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/presence"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
)

var t0 = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)

// fakeClock — ручное время: таймеры срабатывают в Advance.
type fakeClock struct {
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	at      time.Time
	fn      func()
	stopped bool
	fired   bool
}

func (t *fakeTimer) Stop() bool {
	active := !t.stopped && !t.fired
	t.stopped = true
	return active
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) AfterFunc(d time.Duration, f func()) Timer {
	t := &fakeTimer{at: c.now.Add(d), fn: f}
	c.timers = append(c.timers, t)
	return t
}

// Advance сдвигает время и вызывает наступившие таймеры.
func (c *fakeClock) Advance(d time.Duration) {
	c.now = c.now.Add(d)
	for _, t := range slices.Clone(c.timers) {
		if !t.stopped && !t.fired && !t.at.After(c.now) {
			t.fired = true
			t.fn()
		}
	}
}

// fakeStore — круг видимости (симметричные пары) и last_seen_at.
type fakeStore struct {
	mu       sync.Mutex
	pairs    map[[2]int64]bool
	seen     map[int64]time.Time
	writes   int
	failSeen bool
}

func newStore() *fakeStore {
	return &fakeStore{pairs: map[[2]int64]bool{}, seen: map[int64]time.Time{}}
}

func (f *fakeStore) link(a, b int64) {
	f.pairs[[2]int64{min(a, b), max(a, b)}] = true
}

func (f *fakeStore) unlink(a, b int64) {
	delete(f.pairs, [2]int64{min(a, b), max(a, b)})
}

func (f *fakeStore) Contacts(_ context.Context, userID int64) ([]presence.Contact, error) {
	out := make([]presence.Contact, 0, len(f.pairs))
	for p := range f.pairs {
		var other int64
		switch userID {
		case p[0]:
			other = p[1]
		case p[1]:
			other = p[0]
		default:
			continue
		}
		out = append(out, presence.Contact{UserID: other, LastSeenAt: f.seen[other]})
	}
	slices.SortFunc(out, func(a, b presence.Contact) int { return int(a.UserID - b.UserID) })
	return out, nil
}

func (f *fakeStore) SetLastSeen(ctx context.Context, ids []int64, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSeen {
		return errors.New("db down")
	}
	f.writes++
	for _, id := range ids {
		if at.After(f.seen[id]) {
			f.seen[id] = at
		}
	}
	return nil
}

// sent — одна рассылка: кому (пользователи или соединение) и что.
type sent struct {
	users []int64
	conn  realtime.ConnID
	event realtime.Event
}

type fakePublisher struct {
	out []sent
}

func (p *fakePublisher) ToUser(_ context.Context, id int64, e realtime.Event) {
	p.out = append(p.out, sent{users: []int64{id}, event: e})
}

func (p *fakePublisher) ToUserExcept(_ context.Context, id int64, _ realtime.ConnID, e realtime.Event) {
	p.out = append(p.out, sent{users: []int64{id}, event: e})
}

func (p *fakePublisher) ToUsers(_ context.Context, ids []int64, e realtime.Event) {
	p.out = append(p.out, sent{users: slices.Clone(ids), event: e})
}

func (p *fakePublisher) ToConn(_ context.Context, id realtime.ConnID, e realtime.Event) {
	p.out = append(p.out, sent{conn: id, event: e})
}

func (p *fakePublisher) ToConns(ctx context.Context, ids []realtime.ConnID, e realtime.Event) {
	for _, id := range ids {
		p.ToConn(ctx, id, e)
	}
}

// take возвращает накопленные рассылки и очищает список.
func (p *fakePublisher) take() []sent {
	out := p.out
	p.out = nil
	return out
}

type env struct {
	svc   *Service
	clock *fakeClock
	store *fakeStore
	pub   *fakePublisher
}

const grace = 30 * time.Second

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{clock: &fakeClock{now: t0}, store: newStore(), pub: &fakePublisher{}}
	svc, err := NewService(Deps{Contacts: e.store, LastSeen: e.store, Events: e.pub, Clock: e.clock}, Config{Grace: grace})
	if err != nil {
		t.Fatal(err)
	}
	svc.spawn = func(fn func()) { fn() } // фоновые задачи — сразу
	e.svc = svc
	return e
}

var ctx = context.Background()

func changed(t *testing.T, s sent) presence.Status {
	t.Helper()
	ev, ok := s.event.(presence.Changed)
	if !ok {
		t.Fatalf("event %T, want presence.Changed", s.event)
	}
	return ev.Status
}

func snapshot(t *testing.T, s sent) []presence.Status {
	t.Helper()
	ev, ok := s.event.(presence.Snapshot)
	if !ok {
		t.Fatalf("event %T, want presence.Snapshot", s.event)
	}
	return ev.Users
}

func TestNewServiceRequiresDeps(t *testing.T) {
	if _, err := NewService(Deps{}, Config{}); err == nil {
		t.Fatal("want error")
	}
}

// Вход: соседям — changed online, вошедшему соединению — снимок.
func TestConnectAnnouncesAndSnapshots(t *testing.T) {
	e := newEnv(t)
	e.store.link(1, 2)
	e.store.link(1, 3)
	e.store.seen[3] = t0.Add(-time.Hour)

	e.svc.Connected(ctx, 2, "c2")
	e.pub.take()
	e.svc.Connected(ctx, 1, "c1")
	out := e.pub.take()
	if len(out) != 2 {
		t.Fatalf("sent %+v, want changed + snapshot", out)
	}
	if st := changed(t, out[0]); !st.Online || st.UserID != 1 || !st.LastSeenAt.IsZero() {
		t.Fatalf("changed %+v", st)
	}
	if !slices.Equal(out[0].users, []int64{2, 3}) {
		t.Fatalf("changed to %v", out[0].users)
	}
	if out[1].conn != "c1" {
		t.Fatalf("snapshot to %+v", out[1])
	}
	want := []presence.Status{{UserID: 2, Online: true}, {UserID: 3, LastSeenAt: t0.Add(-time.Hour)}}
	if got := snapshot(t, out[1]); !slices.Equal(got, want) {
		t.Fatalf("snapshot %+v, want %+v", got, want)
	}
	if e.store.seen[1] != t0 {
		t.Fatalf("last seen on connect = %v", e.store.seen[1])
	}
}

// Выход: ничего до конца паузы, затем changed offline с моментом ухода.
func TestLeaveAfterGrace(t *testing.T) {
	e := newEnv(t)
	e.store.link(1, 2)
	e.svc.Connected(ctx, 1, "c1")
	e.pub.take()

	e.clock.Advance(time.Minute)
	left := e.clock.now
	e.svc.Disconnected(ctx, 1)
	e.clock.Advance(grace - time.Second)
	if out := e.pub.take(); len(out) != 0 {
		t.Fatalf("sent during grace: %+v", out)
	}
	e.clock.Advance(time.Second)
	out := e.pub.take()
	if len(out) != 1 {
		t.Fatalf("sent %+v", out)
	}
	if st := changed(t, out[0]); st.Online || st.LastSeenAt != left {
		t.Fatalf("changed %+v, want offline at %v", st, left)
	}
	if e.store.seen[1] != left {
		t.Fatalf("stored last seen %v", e.store.seen[1])
	}
	// Снимок соседа: из памяти, даже если база отстала.
	e.store.seen[1] = time.Time{}
	e.svc.Connected(ctx, 2, "c2")
	out = e.pub.take()
	if got := snapshot(t, out[len(out)-1]); len(got) != 1 || got[0].Online || got[0].LastSeenAt != left {
		t.Fatalf("snapshot %+v", got)
	}
}

// Переподключение в паузе: ни одного changed, только снимок новому соединению.
func TestReconnectWithinGrace(t *testing.T) {
	e := newEnv(t)
	e.store.link(1, 2)
	e.svc.Connected(ctx, 1, "c1")
	e.pub.take()

	e.svc.Disconnected(ctx, 1)
	e.clock.Advance(grace / 2)
	e.svc.Connected(ctx, 1, "c1b")
	out := e.pub.take()
	if len(out) != 1 || out[0].conn != "c1b" {
		t.Fatalf("sent %+v, want only the snapshot", out)
	}
	e.clock.Advance(grace)
	if out := e.pub.take(); len(out) != 0 {
		t.Fatalf("stale grace timer fired: %+v", out)
	}
}

// Два устройства: закрытие одного — ничего; обоих — выход после паузы.
func TestTwoDevices(t *testing.T) {
	e := newEnv(t)
	e.store.link(1, 2)
	e.svc.Connected(ctx, 1, "a")
	e.svc.Connected(ctx, 1, "b")
	out := e.pub.take()
	if len(out) != 3 { // changed один раз + два снимка
		t.Fatalf("sent %+v", out)
	}
	e.svc.Disconnected(ctx, 1)
	e.clock.Advance(2 * grace)
	if out := e.pub.take(); len(out) != 0 {
		t.Fatalf("one device closed: %+v", out)
	}
	e.svc.Disconnected(ctx, 1)
	e.clock.Advance(grace)
	out = e.pub.take()
	if len(out) != 1 || changed(t, out[0]).Online {
		t.Fatalf("sent %+v, want offline", out)
	}
	// Лишнее отключение не уводит счётчик в минус.
	e.svc.Disconnected(ctx, 1)
	e.svc.Connected(ctx, 1, "c")
	out = e.pub.take()
	if len(out) != 2 || !changed(t, out[0]).Online {
		t.Fatalf("sent %+v, want online again", out)
	}
}

// Нет соседей — нет changed; снимок пустой.
func TestNoContacts(t *testing.T) {
	e := newEnv(t)
	e.svc.Connected(ctx, 1, "c1")
	out := e.pub.take()
	if len(out) != 1 || len(snapshot(t, out[0])) != 0 {
		t.Fatalf("sent %+v", out)
	}
}

// Устаревший переход (выход разослан раньше входа) отбрасывается.
func TestStaleTransitionDropped(t *testing.T) {
	e := newEnv(t)
	e.store.link(1, 2)
	var jobs []func()
	e.svc.spawn = func(fn func()) { jobs = append(jobs, fn) }

	e.svc.Connected(ctx, 1, "c1") // job 0: online + снимок
	e.svc.Disconnected(ctx, 1)
	e.clock.Advance(grace) // job 1: offline
	jobs[1]()
	jobs[0]()
	out := e.pub.take()
	var statuses []bool
	for _, s := range out {
		if ev, ok := s.event.(presence.Changed); ok {
			statuses = append(statuses, ev.Status.Online)
		}
	}
	if !slices.Equal(statuses, []bool{false}) {
		t.Fatalf("changed online flags %v, want only [false]", statuses)
	}
}

// ContactsChanged — свежий снимок во все соединения каждого подключённого.
func TestContactsChanged(t *testing.T) {
	e := newEnv(t)
	e.svc.Connected(ctx, 1, "c1")
	e.svc.Connected(ctx, 2, "c2")
	e.pub.take()

	e.store.link(1, 2)
	e.svc.ContactsChanged(ctx, []int64{1, 2, 3})
	out := e.pub.take()
	if len(out) != 2 {
		t.Fatalf("sent %+v", out)
	}
	for i, id := range []int64{1, 2} {
		if !slices.Equal(out[i].users, []int64{id}) {
			t.Fatalf("snapshot %d to %v", i, out[i].users)
		}
		got := snapshot(t, out[i])
		if len(got) != 1 || got[0].UserID != 3-id || !got[0].Online {
			t.Fatalf("snapshot for %d: %+v", id, got)
		}
	}

	e.store.unlink(1, 2)
	e.svc.ContactsChanged(ctx, []int64{1})
	out = e.pub.take()
	if len(out) != 1 || len(snapshot(t, out[0])) != 0 {
		t.Fatalf("after unlink %+v", out)
	}
}

// Остановка: last_seen_at всем в сети и в паузе одним запросом, без событий;
// после остановки сервис молчит.
func TestStop(t *testing.T) {
	e := newEnv(t)
	e.store.link(1, 2)
	e.svc.Connected(ctx, 1, "c1")
	e.svc.Connected(ctx, 2, "c2")
	e.svc.Connected(ctx, 3, "c3")
	e.svc.Disconnected(ctx, 3)
	e.clock.Advance(grace) // 3 вышел до остановки
	e.pub.take()
	writes := e.store.writes

	e.clock.Advance(time.Minute)
	// Хаб при остановке закрывает все соединения.
	e.svc.Disconnected(ctx, 1)
	e.svc.Disconnected(ctx, 2)
	stopAt := e.clock.now
	if err := e.svc.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if e.store.writes != writes+1 {
		t.Fatalf("writes %d, want one more than %d", e.store.writes, writes)
	}
	for _, id := range []int64{1, 2} {
		if !e.store.seen[id].Equal(stopAt) {
			t.Fatalf("user %d last seen %v, want %v", id, e.store.seen[id], stopAt)
		}
	}
	if e.store.seen[3].Equal(stopAt) {
		t.Fatal("user 3 was offline, must keep its own last seen")
	}
	e.clock.Advance(2 * grace)
	e.svc.Connected(ctx, 1, "late")
	e.svc.ContactsChanged(ctx, []int64{1})
	if out := e.pub.take(); len(out) != 0 {
		t.Fatalf("sent after stop: %+v", out)
	}
	if err := e.svc.Stop(ctx); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
}

// Остановка во время паузы: ушедшему пишется время ухода, а не остановки; тем,
// кто в сети, — время остановки. Истёкший контекст остановки запись не отменяет.
func TestStopDuringGrace(t *testing.T) {
	e := newEnv(t)
	e.svc.Connected(ctx, 1, "c1")
	e.svc.Connected(ctx, 2, "c2")
	e.clock.Advance(time.Minute)
	leftAt := e.clock.now
	e.svc.Disconnected(ctx, 2)
	e.clock.Advance(grace / 2)
	stopAt := e.clock.now

	stopCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := e.svc.Stop(stopCtx); err != nil {
		t.Fatal(err)
	}
	if !e.store.seen[1].Equal(stopAt) {
		t.Fatalf("online user last seen %v, want stop time %v", e.store.seen[1], stopAt)
	}
	if !e.store.seen[2].Equal(leftAt) {
		t.Fatalf("leaving user last seen %v, want leave time %v", e.store.seen[2], leftAt)
	}
}

// Ошибка записи last_seen_at при входе не мешает рассылке.
func TestLastSeenWriteFailure(t *testing.T) {
	e := newEnv(t)
	e.store.link(1, 2)
	e.store.failSeen = true
	e.svc.Connected(ctx, 1, "c1")
	if out := e.pub.take(); len(out) != 2 {
		t.Fatalf("sent %+v", out)
	}
	if err := e.svc.Stop(ctx); err == nil {
		t.Fatal("Stop must report the failed write")
	}
}

// Фоновые задачи по умолчанию — горутины; Stop их дожидается.
func TestStopWaitsForBackground(t *testing.T) {
	store := newStore()
	store.link(1, 2)
	pub := &lockedPublisher{}
	svc, err := NewService(Deps{Contacts: store, LastSeen: store, Events: pub}, Config{})
	if err != nil {
		t.Fatal(err)
	}
	svc.Connected(ctx, 1, "c1")
	if err := svc.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if store.seen[1].IsZero() {
		t.Fatal("last seen not written")
	}
}

type lockedPublisher struct {
	mu sync.Mutex
	fakePublisher
}

func (p *lockedPublisher) ToUsers(ctx context.Context, ids []int64, e realtime.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fakePublisher.ToUsers(ctx, ids, e)
}

func (p *lockedPublisher) ToConn(ctx context.Context, id realtime.ConnID, e realtime.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fakePublisher.ToConn(ctx, id, e)
}
