package call_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
)

// guestSide — порты гостей сигнализации (токены и соединения): записывает
// операции вместе с числом кадров, поставленных к этому моменту, — так
// видно, что закрытие идёт после кадров операции.
type guestSide struct {
	pub *fakePub
	mu  sync.Mutex
	ops []string
	// погасшие сессии: места и звонок целиком (в тестах звонок один).
	revoked     map[call.PeerID]bool
	callRevoked bool
}

func (g *guestSide) HasPeer(peer call.PeerID) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.revoked[peer] && !g.callRevoked
}

func (g *guestSide) add(op string) {
	g.pub.mu.Lock()
	n := len(g.pub.log)
	g.pub.mu.Unlock()
	g.mu.Lock()
	g.ops = append(g.ops, fmt.Sprintf("%s@%d", op, n))
	g.mu.Unlock()
}

func (g *guestSide) RevokePeer(peer call.PeerID) bool {
	g.add("revoke " + string(peer))
	g.mu.Lock()
	if g.revoked == nil {
		g.revoked = map[call.PeerID]bool{}
	}
	g.revoked[peer] = true
	g.mu.Unlock()
	return true
}

func (g *guestSide) RevokeCall(call.ID) int {
	g.add("revoke call")
	g.mu.Lock()
	g.callRevoked = true
	g.mu.Unlock()
	return 1
}

func (g *guestSide) CloseGuestPeer(_ context.Context, peer call.PeerID) {
	g.add("close " + string(peer))
}

func (g *guestSide) CloseGuestCall(context.Context, call.ID) { g.add("close call") }

// take возвращает накопленное и очищает журнал.
func (g *guestSide) take() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.ops
	g.ops = nil
	return out
}

func wantOps(t *testing.T, g *guestSide, want ...string) {
	t.Helper()
	if got := g.take(); !slices.Equal(got, want) {
		t.Fatalf("guest ops:\n got %q\nwant %q", got, want)
	}
}

type guestSigEnv struct {
	*sigEnv
	rooms  *memory.CallStore
	guests *guestSide
}

// newGuestSigEnv — сигнализация с портами гостей поверх настоящего
// хранилища комнат.
func newGuestSigEnv(t *testing.T) *guestSigEnv {
	t.Helper()
	rooms := memory.NewCallStore()
	e := &sigEnv{pub: &fakePub{}, records: &fakeRecords{}, clock: &clock{t: now}, members: &fakeMembers{}}
	svc, err := calluc.NewService(calluc.Deps{
		Rooms: rooms, Chats: fakeChats{}, Members: e.members, Users: fakeUsers{},
		Now: e.clock.now, Random: &seqReader{},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := &guestSide{pub: e.pub}
	e.sig, err = calluc.NewSignaling(calluc.SignalingDeps{
		Calls: svc, Events: e.pub, Members: e.members, UserChats: e.members, Records: e.records,
		SweepInterval: 5 * time.Millisecond, GuestTokens: g, GuestConns: g,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &guestSigEnv{sigEnv: e, rooms: rooms, guests: g}
}

const (
	kate  call.PeerID = "guest-kate-000000001"
	oleg  call.PeerID = "guest-oleg-000000001"
	third call.PeerID = "guest-third-00000001"
)

func (e *guestSigEnv) joinGuest(callID call.ID, peer call.PeerID, conn string) (call.ID, error) {
	return e.sig.JoinGuest(ctxTest, calluc.GuestJoinRequest{
		CallID: callID, PeerID: peer, Name: "Гость " + string(peer[6:10]), Conn: call.ConnID(conn),
	})
}

// Вход гостя, чат звонка, сигнал и микрофон гостя, отказы с чужим
// call_id и адресатом из другой комнаты, выход гостя с гашением токена.
func TestSignalingGuestInRoom(t *testing.T) {
	e := newGuestSigEnv(t)
	id, p1 := e.join(t, 10, 1, "c1")
	other, p2 := e.join(t, 11, 2, "c2")
	e.pub.take()

	// Вход: остальным peer.joined и системная строка joined, гостю —
	// call.state без ссылки (чат звонка уже со строкой), участникам чата —
	// сводка.
	got, err := e.joinGuest(id, kate, "g1")
	if err != nil || got != id {
		t.Fatalf("JoinGuest = %v, %v", got, err)
	}
	log := e.pub.take()
	wantSent(t, log, "c1: PeerJoined", "c1: ChatMessageAdded", "g1: StateView", members+": SummaryChanged{2}")
	st := log[2].event.(call.StateView)
	if !st.ForGuest || st.Self != kate || len(st.Room.Peers) != 2 || len(st.Chat) != 1 ||
		st.Chat[0].Kind != call.ChatSystem || st.Chat[0].Event != call.ChatJoined || st.Chat[0].PeerID != kate {
		t.Fatalf("guest call.state = %+v", st)
	}
	if joined := log[0].event.(call.PeerJoined); !joined.Peer.IsGuest || joined.Peer.UserID != 0 {
		t.Errorf("peer.joined = %+v", joined.Peer)
	}

	// Чат звонка: от гостя и от пользователя — всем в комнате, повтор
	// client_id не рассылается.
	if err := e.sig.SendChat(ctxTest, "g1", id, call.ClientID{1}, "привет"); err != nil {
		t.Fatal(err)
	}
	log = e.pub.take()
	wantSent(t, log, "c1,g1: ChatMessageAdded")
	if m := log[0].event.(call.ChatMessageAdded).Message; m.Text != "привет" || m.PeerID != kate || !m.IsGuest {
		t.Errorf("guest chat message = %+v", m)
	}
	if err := e.sig.SendChat(ctxTest, "g1", id, call.ClientID{1}, "привет"); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take())
	if err := e.sig.SendChat(ctxTest, "c1", id, call.ClientID{1}, "и тебе"); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1,g1: ChatMessageAdded")

	// Сигнал гостя пользователю и обратно, микрофон гостя.
	if err := e.sig.Signal(ctxTest, "g1", id, p1, call.SignalDescription, []byte(`{"type":"offer"}`)); err != nil {
		t.Fatal(err)
	}
	log = e.pub.take()
	wantSent(t, log, "c1: Signal")
	if s := log[0].event.(call.Signal); s.From != kate {
		t.Errorf("signal from = %s", s.From)
	}
	if err := e.sig.Signal(ctxTest, "c1", id, kate, call.SignalCandidate, []byte("null")); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "g1: Signal")
	if err := e.sig.SetMedia(ctxTest, "g1", id, true, false); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1,g1: PeerUpdated")

	// Отказы: экран, чужой call_id, адресат из другой комнаты.
	if err := e.sig.StartScreen(ctxTest, "g1", id); !errors.Is(err, call.ErrGuestScreen) {
		t.Errorf("guest screen = %v", err)
	}
	refusals := []struct {
		name string
		err  error
		want error
	}{
		{"leave other call", e.sig.Leave(ctxTest, "g1", other), call.ErrNotInCall},
		{"media other call", e.sig.SetMedia(ctxTest, "g1", other, false, true), call.ErrNotInCall},
		{"chat other call", e.sig.SendChat(ctxTest, "g1", other, call.ClientID{2}, "x"), call.ErrNotInCall},
		{"signal other call", e.sig.Signal(ctxTest, "g1", other, p2, call.SignalCandidate, []byte("null")), call.ErrNotInCall},
		{"signal to other room", e.sig.Signal(ctxTest, "g1", id, p2, call.SignalCandidate, []byte("null")), call.ErrPeerNotFound},
		{"unknown call", e.sig.Leave(ctxTest, "g1", call.ID{0xee}), call.ErrCallNotFound},
		{"guest join twice into other", func() error { _, err := e.joinGuest(call.ID{0xee}, oleg, "g9"); return err }(), call.ErrCallNotFound},
	}
	for _, r := range refusals {
		if !errors.Is(r.err, r.want) {
			t.Errorf("%s: %v, want %v", r.name, r.err, r.want)
		}
	}
	wantSent(t, e.pub.take())
	// Вход в несуществующий звонок гасит токен и закрывает соединение того
	// гостя; остальные отказы гостей не трогают.
	wantOps(t, e.guests, "revoke "+string(oleg)+"@0", "close "+string(oleg)+"@0")

	// Ссылка: только пользователям в звонке.
	e.sig.PublishGuestLink(ctxTest, id, "https://stream.example")
	log = e.pub.take()
	wantSent(t, log, "c1: GuestLinkChanged")
	if ev := log[0].event.(call.GuestLinkChanged); ev.Link != nil || ev.BaseURL != "https://stream.example" || ev.CallID != id {
		t.Errorf("guest link event = %+v", ev)
	}

	// Выход гостя: peer.left и ему, и пользователю, строка left — оставшимся,
	// затем токен гаснет и соединение закрывается (после этих кадров).
	if err := e.sig.Leave(ctxTest, "g1", id); err != nil {
		t.Fatal(err)
	}
	log = e.pub.take()
	wantSent(t, log, "c1,g1: PeerLeft{left}", "c1: ChatMessageAdded", members+": SummaryChanged{1}")
	if m := log[1].event.(call.ChatMessageAdded).Message; m.Event != call.ChatLeft || m.PeerID != kate {
		t.Errorf("left line = %+v", m)
	}
	wantOps(t, e.guests, "revoke "+string(kate)+"@2", "close "+string(kate)+"@2")
	if len(e.records.list) != 0 {
		t.Errorf("guest leave wrote to chat: %+v", e.records.list)
	}

	// Вторая вкладка того же гостя прошла guest.auth до выхода первой: её
	// call.join {} после гашения токена — unauthorized, в комнату она не
	// входит, соединение закрывается.
	if _, err := e.joinGuest(id, kate, "g2"); !errors.Is(err, user.ErrUnauthorized) {
		t.Fatalf("join with revoked session = %v", err)
	}
	wantSent(t, e.pub.take())
	wantOps(t, e.guests, "revoke "+string(kate)+"@0", "close "+string(kate)+"@0")
	if snap, _ := e.rooms.Snapshot(id); len(snap.Peers) != 1 {
		t.Errorf("revoked guest entered the room: %+v", snap.Peers)
	}
}

// Обрыв гостя: место держится, через ReconnectGrace освобождается (lost),
// токен остаётся — гость может войти снова, пока идёт звонок.
func TestSignalingGuestLostKeepsToken(t *testing.T) {
	e := newGuestSigEnv(t)
	id, _ := e.join(t, 10, 1, "c1")
	if _, err := e.joinGuest(id, kate, "g1"); err != nil {
		t.Fatal(err)
	}
	e.pub.take()

	e.sig.ConnectionLost(ctxTest, "g1")
	wantSent(t, e.pub.take(), "c1: PeerUpdated{reconnecting}")
	// Вернулся вовремя: замена удержанного места без строки joined.
	if _, err := e.joinGuest(id, kate, "g2"); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1: PeerLeft{replaced}", "c1: PeerJoined", "g2: StateView", members+": SummaryChanged{2}")

	e.sig.ConnectionLost(ctxTest, "g2")
	e.pub.take()
	e.clock.advance(call.ReconnectGrace)
	e.sig.Sweep(ctxTest)
	wantSent(t, e.pub.take(), "c1: PeerLeft{lost}", "c1: ChatMessageAdded", members+": SummaryChanged{1}")
	wantOps(t, e.guests)

	// Токен жив: вход снова — новое место, снова строка joined.
	if _, err := e.joinGuest(id, kate, "g3"); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1: PeerJoined", "c1: ChatMessageAdded", "g3: StateView", members+": SummaryChanged{2}")
	wantOps(t, e.guests)
}

// Конец звонка (вышел последний пользователь): гостям call.ended, затем
// гаснут все токены звонка и закрываются соединения его гостей; запись
// call_ended в чат — от пользователя.
func TestSignalingGuestCallEnded(t *testing.T) {
	e := newGuestSigEnv(t)
	id, _ := e.join(t, 10, 1, "c1")
	for _, g := range []struct {
		peer call.PeerID
		conn string
	}{{kate, "g1"}, {oleg, "g2"}} {
		if _, err := e.joinGuest(id, g.peer, g.conn); err != nil {
			t.Fatal(err)
		}
	}
	e.sig.ConnectionLost(ctxTest, "g2") // удерживаемое место без соединения
	e.pub.take()

	if err := e.sig.Leave(ctxTest, "c1", id); err != nil {
		t.Fatal(err)
	}
	log := e.pub.take()
	wantSent(t, log, "c1,g1: PeerLeft{left}", "g1: CallEnded{ended}", members+": SummaryChanged{null}")
	wantOps(t, e.guests, "revoke call@2", "close call@2")
	if len(e.records.list) != 1 || e.records.list[0].authorID != 1 || e.records.list[0].ev.Type != chat.EventCallEnded {
		t.Errorf("records = %+v", e.records.list)
	}

	// Вернувшийся гость с погасшим токеном (звонок закрыт) — unauthorized,
	// соединение закрывается.
	if _, err := e.joinGuest(id, oleg, "g3"); !errors.Is(err, user.ErrUnauthorized) {
		t.Fatalf("join closed room = %v", err)
	}
	wantSent(t, e.pub.take())
	wantOps(t, e.guests, "revoke "+string(oleg)+"@0", "close "+string(oleg)+"@0")
}

// Остановка сервера закрывает комнату с гостем так же: call.ended, затем
// токены и соединения гостей.
func TestSignalingShutdownClosesGuests(t *testing.T) {
	e := newGuestSigEnv(t)
	id, _ := e.join(t, 10, 1, "c1")
	if _, err := e.joinGuest(id, kate, "g1"); err != nil {
		t.Fatal(err)
	}
	e.pub.take()
	if err := e.sig.Shutdown(ctxTest); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1,g1: CallEnded{ended}", members+": SummaryChanged{null}")
	wantOps(t, e.guests, "revoke call@1", "close call@1")
	if _, err := e.joinGuest(id, oleg, "g2"); !errors.Is(err, call.ErrUnavailable) {
		t.Errorf("guest join after shutdown = %v", err)
	}
}

// Мест 5 вместе с гостями: шестому гостю — room_full, без рассылки.
func TestSignalingGuestRoomFull(t *testing.T) {
	e := newGuestSigEnv(t)
	id, _ := e.join(t, 10, 1, "c1")
	for u := int64(2); u <= 4; u++ {
		e.join(t, 10, u, fmt.Sprint("c", u))
	}
	if _, err := e.joinGuest(id, kate, "g1"); err != nil {
		t.Fatal(err)
	}
	e.pub.take()
	if _, err := e.joinGuest(id, oleg, "g2"); !errors.Is(err, call.ErrRoomFull) {
		t.Fatalf("sixth = %v, want ErrRoomFull", err)
	}
	wantSent(t, e.pub.take())
	wantOps(t, e.guests)
}

// hookedRooms — хранилище, которое сразу после входа (Join) вызывает
// during: так в окно «снимок для call.state уже взят, кадр ещё не
// поставлен» попадает чужая операция.
type hookedRooms struct {
	*memory.CallStore
	during func()
}

func (h *hookedRooms) Join(in call.JoinInput) (call.JoinResult, error) {
	res, err := h.CallStore.Join(in)
	if h.during != nil {
		h.during()
	}
	return res, err
}

// Гонка call.guest_link со входом: ссылку создают в тот момент, когда
// вошедший уже получил снимок без неё, но его call.state ещё не поставлен.
// Рассылка ссылки ждёт блокировку входа, поэтому у вошедшего последним
// приходит call.guest_link со ссылкой, а не устаревший call.state без неё.
func TestSignalingGuestLinkWaitsForJoin(t *testing.T) {
	e := newGuestSigEnv(t)
	rooms := &hookedRooms{CallStore: e.rooms}
	svc, err := calluc.NewService(calluc.Deps{
		Rooms: rooms, Chats: fakeChats{}, Members: e.members, Users: fakeUsers{}, Now: e.clock.now, Random: &seqReader{},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.sig, err = calluc.NewSignaling(calluc.SignalingDeps{
		Calls: svc, Events: e.pub, Members: e.members, UserChats: e.members, Records: e.records,
	})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := e.join(t, 10, 1, "c1")
	e.pub.take()

	published := make(chan struct{})
	rooms.during = func() {
		rooms.during = nil
		go func() {
			defer close(published)
			if _, _, err := e.rooms.CreateGuestLink(10, 1, call.GuestLink{Token: "bGlua1Rva2VuMDAwMDAwMDE", CreatedBy: 1, CreatedAt: now}); err != nil {
				t.Errorf("create link: %v", err)
				return
			}
			e.sig.PublishGuestLink(ctxTest, id, "https://stream.example")
		}()
		// Без общей блокировки рассылка успела бы целиком — даём ей время.
		select {
		case <-published:
		case <-time.After(50 * time.Millisecond):
		}
	}
	e.join(t, 10, 2, "c2")
	<-published

	last := map[string]string{}
	for _, s := range e.pub.take() {
		switch ev := s.event.(type) {
		case call.StateView:
			last[s.to] = linkToken(ev.Room.GuestLink)
		case call.GuestLinkChanged:
			for _, c := range strings.Split(s.to, ",") {
				last[c] = linkToken(ev.Link)
			}
		}
	}
	for _, c := range []string{"c1", "c2"} {
		if last[c] != "bGlua1Rva2VuMDAwMDAwMDE" {
			t.Errorf("%s: last link %q, want the new link (frames %v)", c, last[c], last)
		}
	}
}

func linkToken(l *call.GuestLink) string {
	if l == nil {
		return "null"
	}
	return l.Token
}

// Личный вызов и звонок с портами гостей работают как без них: гостей там
// нет, call_missed и call_ended пишутся, гостевых операций нет; гость в
// личную комнату не входит.
func TestSignalingDirectIgnoresGuests(t *testing.T) {
	e := newGuestSigEnv(t)
	id := e.invite(t, 20, 1, "c1")
	e.pub.take()
	if _, err := e.joinGuest(id, kate, "g1"); !errors.Is(err, call.ErrCallNotFound) {
		t.Fatalf("guest into ringing direct call = %v", err)
	}
	wantOps(t, e.guests, "revoke "+string(kate)+"@0", "close "+string(kate)+"@0")
	if err := e.sig.Decline(ctxTest, "c2", 2, id); err != nil {
		t.Fatal(err)
	}
	e.wantRecords(t, missed(20, 1, chat.MissedDeclined))

	id = e.invite(t, 20, 1, "c1")
	if err := e.accept(id, 2, "c2"); err != nil {
		t.Fatal(err)
	}
	if err := e.sig.Leave(ctxTest, "c1", id); err != nil {
		t.Fatal(err)
	}
	if n := len(e.records.list); n != 1 || e.records.list[0].ev.Type != chat.EventCallEnded {
		t.Errorf("records = %+v", e.records.list)
	}
	wantOps(t, e.guests)
}
