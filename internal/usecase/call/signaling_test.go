package call_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
	"github.com/arrowwhi/messenger-stream/internal/usecase/call/mocks"
)

// sent — одна публикация: кому (соединения "c…" или пользователи "u…") и что.
type sent struct {
	to    string
	event realtime.Event
}

// fakePub записывает публикации по порядку.
type fakePub struct {
	mu  sync.Mutex
	log []sent
}

func (p *fakePub) add(to []string, e realtime.Event) {
	sort.Strings(to)
	p.mu.Lock()
	p.log = append(p.log, sent{to: strings.Join(to, ","), event: e})
	p.mu.Unlock()
}

func (p *fakePub) ToUser(_ context.Context, id int64, e realtime.Event) {
	p.add([]string{fmt.Sprintf("u%d", id)}, e)
}

func (p *fakePub) ToUserExcept(_ context.Context, id int64, except realtime.ConnID, e realtime.Event) {
	p.add([]string{fmt.Sprintf("u%d-%s", id, except)}, e)
}

func (p *fakePub) ToUsers(_ context.Context, ids []int64, e realtime.Event) {
	to := make([]string, 0, len(ids))
	for _, id := range ids {
		to = append(to, fmt.Sprintf("u%d", id))
	}
	p.add(to, e)
}

func (p *fakePub) ToConn(_ context.Context, c realtime.ConnID, e realtime.Event) {
	p.add([]string{string(c)}, e)
}

func (p *fakePub) ToConns(_ context.Context, cs []realtime.ConnID, e realtime.Event) {
	to := make([]string, 0, len(cs))
	for _, c := range cs {
		to = append(to, string(c))
	}
	p.add(to, e)
}

// take возвращает накопленное и очищает журнал.
func (p *fakePub) take() []sent {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.log
	p.log = nil
	return out
}

// describe — журнал в виде строк «получатели: тип».
func describe(log []sent) []string {
	out := make([]string, 0, len(log))
	for _, s := range log {
		name := strings.TrimPrefix(fmt.Sprintf("%T", s.event), "call.")
		switch ev := s.event.(type) {
		case call.PeerLeft:
			name += "{" + string(ev.Reason) + "}"
		case call.PeerUpdated:
			if ev.Peer.Reconnecting {
				name += "{reconnecting}"
			}
		case call.SummaryChanged:
			if ev.Summary == nil {
				name += "{null}"
			} else {
				name += fmt.Sprintf("{%d}", ev.Summary.Count())
			}
		case call.CallEnded:
			name += "{" + string(ev.Reason) + "}"
		case call.StateView:
			if ev.Room.State == call.StateRinging {
				name += "{ringing}"
			}
		case call.ScreenChanged:
			if ev.PeerID == "" {
				name += "{null}"
			}
		}
		out = append(out, s.to+": "+name)
	}
	return out
}

func wantSent(t *testing.T, got []sent, want ...string) {
	t.Helper()
	if d := describe(got); !slices.Equal(d, want) {
		t.Fatalf("published:\n got %q\nwant %q", d, want)
	}
}

// fakeChats — чаты 10 и 11 (группы), личные 20 (1 и 2), 21 (1 и 3), 22 (2 и
// 3); участники — 1…4.
type fakeChats struct{}

func (fakeChats) Get(_ context.Context, id int64) (chat.Chat, error) {
	switch id {
	case 10, 11:
		return chat.Chat{ID: id, Type: chat.TypeGroup, Title: fmt.Sprint("Группа ", id)}, nil
	case 20:
		return chat.Chat{ID: id, Type: chat.TypeDirect, DirectUserLo: 1, DirectUserHi: 2}, nil
	case 21:
		return chat.Chat{ID: id, Type: chat.TypeDirect, DirectUserLo: 1, DirectUserHi: 3}, nil
	case 22:
		return chat.Chat{ID: id, Type: chat.TypeDirect, DirectUserLo: 2, DirectUserHi: 3}, nil
	}
	return chat.Chat{}, chat.ErrChatNotFound
}

type fakeMembers struct{ errIDs error }

func (fakeMembers) Get(_ context.Context, chatID, userID int64) (chat.Member, error) {
	if userID > 4 {
		return chat.Member{}, chat.ErrNotMember
	}
	return chat.Member{ChatID: chatID, UserID: userID}, nil
}

func (m fakeMembers) IDs(context.Context, int64) ([]int64, error) {
	if m.errIDs != nil {
		return nil, m.errIDs
	}
	return []int64{1, 2, 3, 4}, nil
}

func (fakeMembers) ChatIDs(_ context.Context, userID int64) ([]int64, error) {
	if userID == 4 {
		return nil, nil
	}
	return []int64{10, 11, 20}, nil
}

type fakeUsers struct{}

func (fakeUsers) ByID(_ context.Context, id int64) (user.User, error) {
	return user.User{ID: id, Name: fmt.Sprint("user ", id)}, nil
}

// record — запись итога звонка в чат.
type record struct {
	chatID, authorID int64
	ev               chat.SystemEvent
}

type fakeRecords struct {
	mu   sync.Mutex
	list []record
	err  error
}

func (r *fakeRecords) AddCallRecord(_ context.Context, chatID, authorID int64, ev chat.SystemEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list = append(r.list, record{chatID, authorID, ev})
	return r.err
}

// clock — управляемые часы.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type sigEnv struct {
	sig     *calluc.Signaling
	pub     *fakePub
	records *fakeRecords
	clock   *clock
	members *fakeMembers
}

func newSigEnv(t *testing.T, rooms call.Store) *sigEnv {
	t.Helper()
	if rooms == nil {
		rooms = memory.NewCallStore()
	}
	e := &sigEnv{pub: &fakePub{}, records: &fakeRecords{}, clock: &clock{t: now}, members: &fakeMembers{}}
	svc, err := calluc.NewService(calluc.Deps{
		Rooms: rooms, Chats: fakeChats{}, Members: e.members, Users: fakeUsers{},
		Now: e.clock.now, Random: &seqReader{},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.sig, err = calluc.NewSignaling(calluc.SignalingDeps{
		Calls: svc, Events: e.pub, Members: e.members, UserChats: e.members, Records: e.records,
		SweepInterval: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// join входит пользователем и возвращает его peer_id из call.state.
func (e *sigEnv) join(t *testing.T, chatID, userID int64, conn string) (call.ID, call.PeerID) {
	t.Helper()
	id, err := e.sig.Join(ctxTest, calluc.JoinRequest{ChatID: chatID, UserID: userID, Conn: call.ConnID(conn)})
	if err != nil {
		t.Fatalf("Join(chat %d, user %d, %s): %v", chatID, userID, conn, err)
	}
	return id, e.selfOf(t, conn)
}

// selfOf — peer_id из последнего call.state соединения (журнал не очищается).
func (e *sigEnv) selfOf(t *testing.T, conn string) call.PeerID {
	t.Helper()
	e.pub.mu.Lock()
	defer e.pub.mu.Unlock()
	for i := len(e.pub.log) - 1; i >= 0; i-- {
		if st, ok := e.pub.log[i].event.(call.StateView); ok && e.pub.log[i].to == conn {
			return st.Self
		}
	}
	t.Fatalf("no call.state for %s", conn)
	return ""
}

const members = "u1,u2,u3,u4"

func TestNewSignaling(t *testing.T) {
	if _, err := calluc.NewSignaling(calluc.SignalingDeps{}); err == nil {
		t.Error("NewSignaling without deps must fail")
	}
}

func TestSignalingJoinAndLeave(t *testing.T) {
	e := newSigEnv(t, nil)

	// Первый вход создаёт комнату: остальных нет, call.state — только
	// вошедшему, после него сводка участникам чата.
	id, p1 := e.join(t, 10, 1, "c1")
	log := e.pub.take()
	wantSent(t, log, "c1: StateView", members+": SummaryChanged{1}")
	st := log[0].event.(call.StateView)
	if st.Room.ID != id || st.Self != p1 || st.ForGuest || st.Room.Title != "Группа 10" || len(st.Chat) != 0 {
		t.Errorf("call.state = %+v", st)
	}

	_, p2 := e.join(t, 10, 2, "c2")
	wantSent(t, e.pub.take(), "c1: PeerJoined", "c2: StateView", members+": SummaryChanged{2}")

	// Та же Анна с другой вкладки: старой вкладке и Борису — replaced, затем
	// peer.joined Борису; новой вкладке — только call.state.
	_, p1b := e.join(t, 10, 1, "c3")
	log = e.pub.take()
	wantSent(t, log, "c1,c2: PeerLeft{replaced}", "c2: PeerJoined", "c3: StateView", members+": SummaryChanged{2}")
	if left := log[0].event.(call.PeerLeft); left.Peer.ID != p1 {
		t.Errorf("replaced peer = %s, want %s", left.Peer.ID, p1)
	}
	if p1b == p1 {
		t.Error("new seat must get a new peer_id")
	}

	// Выход Бориса: оставшимся и самому ушедшему.
	if err := e.sig.Leave(ctxTest, "c2", id); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c2,c3: PeerLeft{left}", members+": SummaryChanged{1}")
	_ = p2

	// Выход последнего пользователя закрывает комнату: call.ended оставшимся
	// (никого), сводка null, call_ended в чат от вышедшего.
	e.clock.advance(95 * time.Second)
	if err := e.sig.Leave(ctxTest, "c3", id); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c3: PeerLeft{left}", members+": SummaryChanged{null}")
	want := []record{{10, 1, chat.SystemEvent{Type: chat.EventCallEnded, DurationSec: 95}}}
	if !reflect.DeepEqual(e.records.list, want) {
		t.Errorf("records = %+v, want %+v", e.records.list, want)
	}

	// Повторный выход — нет комнаты.
	if err := e.sig.Leave(ctxTest, "c3", id); !errors.Is(err, call.ErrCallNotFound) {
		t.Errorf("Leave closed = %v, want ErrCallNotFound", err)
	}
}

// Вход в другой звонок: события прежней комнаты (её участникам и самому
// ушедшему) идут первыми, затем — новой.
func TestSignalingJoinOtherRoomPreviousFirst(t *testing.T) {
	e := newSigEnv(t, nil)
	idA, _ := e.join(t, 10, 1, "c1")
	e.join(t, 10, 2, "c2")
	e.pub.take()

	idB, _ := e.join(t, 11, 1, "c1")
	log := e.pub.take()
	wantSent(t, log,
		"c1,c2: PeerLeft{left}", "c1: StateView",
		members+": SummaryChanged{1}", members+": SummaryChanged{1}")
	if log[0].event.(call.PeerLeft).CallID != idA || log[1].event.(call.StateView).Room.ID != idB {
		t.Errorf("rooms mixed up: %+v", log)
	}
	if s := log[2].event.(call.SummaryChanged); s.ChatID != 10 || s.Summary.CallID != idA {
		t.Errorf("first summary = %+v", s)
	}
	if s := log[3].event.(call.SummaryChanged); s.ChatID != 11 {
		t.Errorf("second summary = %+v", s)
	}
}

func TestSignalingErrors(t *testing.T) {
	e := newSigEnv(t, nil)
	if _, err := e.sig.Join(ctxTest, calluc.JoinRequest{ChatID: 99, UserID: 1, Conn: "c1"}); !errors.Is(err, chat.ErrChatNotFound) {
		t.Errorf("Join missing chat = %v", err)
	}
	if _, err := e.sig.Join(ctxTest, calluc.JoinRequest{ChatID: 10, UserID: 9, Conn: "c1"}); !errors.Is(err, chat.ErrNotMember) {
		t.Errorf("Join not member = %v", err)
	}
	if _, err := e.sig.Join(ctxTest, calluc.JoinRequest{ChatID: 20, UserID: 1, Conn: "c1"}); !errors.Is(err, call.ErrCallNotFound) {
		t.Errorf("Join direct without call = %v", err)
	}
	id, _ := e.join(t, 10, 1, "c1")
	e.join(t, 10, 2, "c2")
	e.pub.take()
	if err := e.sig.SetMedia(ctxTest, "c9", id, true, true); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("SetMedia foreign = %v", err)
	}
	if err := e.sig.StartScreen(ctxTest, "c1", call.ID{9}); !errors.Is(err, call.ErrCallNotFound) {
		t.Errorf("StartScreen unknown call = %v", err)
	}
	wantSent(t, e.pub.take())
}

func TestSignalingMediaScreenChat(t *testing.T) {
	e := newSigEnv(t, nil)
	id, _ := e.join(t, 10, 1, "c1")
	e.join(t, 10, 2, "c2")
	e.pub.take()

	if err := e.sig.SetMedia(ctxTest, "c1", id, true, true); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1,c2: PeerUpdated")
	if err := e.sig.SetMedia(ctxTest, "c1", id, true, true); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take()) // без изменений — без событий

	if err := e.sig.StartScreen(ctxTest, "c1", id); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1,c2: ScreenChanged")
	if err := e.sig.StartScreen(ctxTest, "c2", id); !errors.Is(err, call.ErrScreenBusy) {
		t.Errorf("second screen = %v, want ErrScreenBusy", err)
	}
	if err := e.sig.StopScreen(ctxTest, "c1", id); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1,c2: ScreenChanged{null}")

	clientID := call.ClientID{1}
	if err := e.sig.SendChat(ctxTest, "c2", id, clientID, " привет "); err != nil {
		t.Fatal(err)
	}
	log := e.pub.take()
	wantSent(t, log, "c1,c2: ChatMessageAdded")
	if m := log[0].event.(call.ChatMessageAdded).Message; m.Text != "привет" {
		t.Errorf("chat message = %+v", m)
	}
	// Повтор client_id — без рассылки.
	if err := e.sig.SendChat(ctxTest, "c2", id, clientID, "привет"); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take())
}

func TestSignalingSignal(t *testing.T) {
	e := newSigEnv(t, nil)
	id, p1 := e.join(t, 10, 1, "c1")
	_, p2 := e.join(t, 10, 2, "c2")
	_, p3 := e.join(t, 10, 3, "c3")
	other, _ := e.join(t, 11, 4, "c4")
	e.pub.take()

	data := []byte(`{"type":"offer","sdp":"v=0"}`)
	if err := e.sig.Signal(ctxTest, "c1", id, p2, call.SignalDescription, data); err != nil {
		t.Fatal(err)
	}
	log := e.pub.take()
	wantSent(t, log, "c2: Signal")
	sig := log[0].event.(call.Signal)
	if sig.CallID != id || sig.From != p1 || sig.Kind != call.SignalDescription || string(sig.Data) != string(data) {
		t.Errorf("signal = %+v", sig)
	}

	cases := []struct {
		name string
		conn call.ConnID
		call call.ID
		to   call.PeerID
		want error
	}{
		{"sender not in call", "c9", id, p2, call.ErrNotInCall},
		{"sender in another call", "c4", id, p2, call.ErrNotInCall},
		{"unknown call", "c1", call.ID{9}, p2, call.ErrCallNotFound},
		{"target not in this room", "c1", id, "nobody-0123456789abc", call.ErrPeerNotFound},
	}
	for _, tc := range cases {
		if err := e.sig.Signal(ctxTest, tc.conn, tc.call, tc.to, call.SignalCandidate, []byte("null")); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	_ = other

	// Адресат переподключается: сигнал теряется без ошибки.
	e.sig.ConnectionLost(ctxTest, "c3")
	e.pub.take()
	if err := e.sig.Signal(ctxTest, "c1", id, p3, call.SignalCandidate, []byte("null")); err != nil {
		t.Errorf("signal to reconnecting = %v", err)
	}
	wantSent(t, e.pub.take())
}

// Обрыв: место удерживается (reconnecting), уборка через ReconnectGrace
// освобождает его (lost), снимает показ экрана; последний ушедший закрывает
// комнату и пишет call_ended.
func TestSignalingConnectionLostAndSweep(t *testing.T) {
	e := newSigEnv(t, nil)
	id, _ := e.join(t, 10, 1, "c1")
	e.join(t, 10, 2, "c2")
	if err := e.sig.StartScreen(ctxTest, "c2", id); err != nil {
		t.Fatal(err)
	}
	e.pub.take()

	e.sig.ConnectionLost(ctxTest, "c2")
	wantSent(t, e.pub.take(), "c1: PeerUpdated{reconnecting}")
	e.sig.ConnectionLost(ctxTest, "c-unknown")
	wantSent(t, e.pub.take())

	e.clock.advance(call.ReconnectGrace - time.Second)
	e.sig.Sweep(ctxTest)
	wantSent(t, e.pub.take())

	e.clock.advance(time.Second)
	e.sig.Sweep(ctxTest)
	wantSent(t, e.pub.take(), "c1: PeerLeft{lost}", "c1: ScreenChanged{null}", members+": SummaryChanged{1}")

	// Последний пользователь оборвался и не вернулся: комната закрыта, автор
	// call_ended — он.
	e.sig.ConnectionLost(ctxTest, "c1")
	e.pub.take()
	e.clock.advance(call.ReconnectGrace)
	e.sig.Sweep(ctxTest)
	wantSent(t, e.pub.take(), members+": SummaryChanged{null}")
	if len(e.records.list) != 1 || e.records.list[0].authorID != 1 || e.records.list[0].ev.Type != chat.EventCallEnded {
		t.Errorf("records = %+v", e.records.list)
	}
}

// Общий тикер вызывает уборку сам и останавливается Shutdown.
func TestSignalingRunTicker(t *testing.T) {
	e := newSigEnv(t, nil)
	e.join(t, 10, 1, "c1")
	e.join(t, 10, 2, "c2")
	e.sig.ConnectionLost(ctxTest, "c2")
	e.pub.take()
	e.clock.advance(call.ReconnectGrace)

	done := make(chan struct{})
	go func() {
		defer close(done)
		e.sig.Run(context.Background())
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if log := e.pub.take(); len(log) > 0 {
			wantSent(t, log, "c1: PeerLeft{lost}", members+": SummaryChanged{1}")
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sweep did not run")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := e.sig.Shutdown(ctxTest); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop on Shutdown")
	}
}

// Удалённого из группы выводят из звонка: оставшимся и ему самому
// peer.left {left}, участникам — сводка.
func TestSignalingRemoveUser(t *testing.T) {
	e := newSigEnv(t, nil)
	e.join(t, 10, 1, "c1")
	e.join(t, 10, 2, "c2")
	e.pub.take()

	e.sig.RemoveUser(ctxTest, 10, 2)
	wantSent(t, e.pub.take(), "c1,c2: PeerLeft{left}", members+": SummaryChanged{1}")
	e.sig.RemoveUser(ctxTest, 10, 2) // уже не в звонке
	wantSent(t, e.pub.take())

	// Последний удалённый закрывает комнату; запись — от него.
	e.sig.RemoveUser(ctxTest, 10, 1)
	wantSent(t, e.pub.take(), "c1: PeerLeft{left}", members+": SummaryChanged{null}")
	if len(e.records.list) != 1 || e.records.list[0].authorID != 1 {
		t.Errorf("records = %+v", e.records.list)
	}
}

// Ошибка записи call_ended и чтения участников чата не ломает остальную
// рассылку.
func TestSignalingFailuresDoNotStopPublishing(t *testing.T) {
	e := newSigEnv(t, nil)
	id, _ := e.join(t, 10, 1, "c1")
	e.pub.take()
	e.records.err = errDB
	e.members.errIDs = errDB
	if err := e.sig.Leave(ctxTest, "c1", id); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1: PeerLeft{left}")
	if len(e.records.list) != 1 {
		t.Errorf("records = %+v", e.records.list)
	}
}

func TestSignalingUserReady(t *testing.T) {
	e := newSigEnv(t, nil)
	id, _ := e.join(t, 10, 1, "c1")
	got, ringing, err := e.sig.UserReady(ctxTest, 2)
	if err != nil || len(got) != 1 || got[0].CallID != id || got[0].Count() != 1 || len(ringing) != 0 {
		t.Errorf("UserReady = %+v, %+v, %v", got, ringing, err)
	}
	if got, ringing, err := e.sig.UserReady(ctxTest, 4); err != nil || len(got) != 0 || len(ringing) != 0 {
		t.Errorf("UserReady without chats = %+v, %+v, %v", got, ringing, err)
	}
}

// Остановка: все комнаты закрываются — call.ended всем местам, сводка null,
// call_ended в чаты; новые входы отклоняются.
func TestSignalingShutdown(t *testing.T) {
	e := newSigEnv(t, nil)
	e.join(t, 10, 1, "c1")
	e.join(t, 10, 2, "c2")
	e.clock.advance(time.Minute)
	e.pub.take()

	if err := e.sig.Shutdown(ctxTest); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1,c2: CallEnded{ended}", members+": SummaryChanged{null}")
	want := []record{{10, 1, chat.SystemEvent{Type: chat.EventCallEnded, DurationSec: 60}}}
	if !reflect.DeepEqual(e.records.list, want) {
		t.Errorf("records = %+v, want %+v", e.records.list, want)
	}
	if _, err := e.sig.Join(ctxTest, calluc.JoinRequest{ChatID: 10, UserID: 1, Conn: "c1"}); !errors.Is(err, call.ErrUnavailable) {
		t.Errorf("Join after shutdown = %v, want ErrUnavailable", err)
	}
	if err := e.sig.Shutdown(ctxTest); err != nil {
		t.Errorf("second Shutdown = %v", err)
	}
	wantSent(t, e.pub.take())
}

// JoinGuest может вернуть ErrCallNotFound вместе с событиями закрытия прежней
// комнаты соединения: они рассылаются, ошибка возвращается, call.state нет.
func TestSignalingPublishesOnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	rooms := mocks.NewMockStore(ctrl)
	e := newSigEnv(t, rooms)
	prev := call.ID{7}
	user := call.Peer{ID: "old-seat-0123456789", ConnID: "g1", UserID: 1}
	guest := call.Peer{ID: "guest-0123456789abcd", ConnID: "g2", IsGuest: true}
	rooms.EXPECT().JoinGuest(call.ID{8}, gomock.Any(), gomock.Any()).Return(call.JoinResult{Result: call.Result{Events: []call.Event{
		call.PeerLeft{CallID: prev, ChatID: 10, Peer: user, Reason: call.LeftByUser},
		call.CallEnded{CallID: prev, ChatID: 10, Kind: call.KindGroup, Reason: call.EndEnded, Duration: 5 * time.Second, LastUserID: 1, Remaining: []call.Peer{guest}},
	}}}, call.ErrCallNotFound)
	rooms.EXPECT().SnapshotByChat(int64(10)).Return(call.Snapshot{}, false)

	_, err := e.sig.JoinGuest(ctxTest, calluc.GuestJoinRequest{CallID: call.ID{8}, PeerID: "p", Name: "Гость", Conn: "g1"})
	if !errors.Is(err, call.ErrCallNotFound) {
		t.Fatalf("JoinGuest = %v, want ErrCallNotFound", err)
	}
	wantSent(t, e.pub.take(), "g1,g2: PeerLeft{left}", "g2: CallEnded{ended}", members+": SummaryChanged{null}")
	if len(e.records.list) != 1 || e.records.list[0].ev.DurationSec != 5 {
		t.Errorf("records = %+v", e.records.list)
	}
}

// В личном звонке call.ended получает и тот, кто положил трубку.
func TestSignalingDirectHangupBothSides(t *testing.T) {
	ctrl := gomock.NewController(t)
	rooms := mocks.NewMockStore(ctrl)
	e := newSigEnv(t, rooms)
	id := call.ID{3}
	me := call.Peer{ID: "me-0123456789abcdef", ConnID: "c1", UserID: 1}
	peer := call.Peer{ID: "peer-0123456789abcde", ConnID: "c2", UserID: 2}
	rooms.EXPECT().Leave(call.ConnID("c1"), id, gomock.Any()).Return(call.Result{Events: []call.Event{
		call.PeerLeft{CallID: id, ChatID: 20, Peer: me, Reason: call.LeftByUser},
		call.CallEnded{CallID: id, ChatID: 20, Kind: call.KindDirect, Reason: call.EndHangup, Duration: time.Minute, LastUserID: 1, Remaining: []call.Peer{peer}},
	}}, nil)
	rooms.EXPECT().SnapshotByChat(int64(20)).Return(call.Snapshot{}, false)
	if err := e.sig.Leave(ctxTest, "c1", id); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1,c2: PeerLeft{left}", "c1,c2: CallEnded{hangup}", members+": SummaryChanged{null}")
}
