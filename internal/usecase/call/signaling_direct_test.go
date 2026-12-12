package call_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
)

// invite звонит из личного чата chatID пользователем userID с соединения conn.
func (e *sigEnv) invite(t *testing.T, chatID, userID int64, conn string) call.ID {
	t.Helper()
	id, err := e.sig.Invite(ctxTest, calluc.InviteRequest{ChatID: chatID, UserID: userID, Conn: call.ConnID(conn)})
	if err != nil {
		t.Fatalf("Invite(chat %d, user %d): %v", chatID, userID, err)
	}
	return id
}

func (e *sigEnv) accept(id call.ID, userID int64, conn string) error {
	return e.sig.Accept(ctxTest, calluc.AcceptRequest{CallID: id, UserID: userID, Conn: call.ConnID(conn)})
}

func (e *sigEnv) wantRecords(t *testing.T, want ...record) {
	t.Helper()
	e.records.mu.Lock()
	defer e.records.mu.Unlock()
	if !reflect.DeepEqual(e.records.list, want) {
		t.Errorf("records = %+v, want %+v", e.records.list, want)
	}
	e.records.list = nil
}

func missed(chatID, author int64, reason chat.MissedReason) record {
	return record{chatID, author, chat.SystemEvent{Type: chat.EventCallMissed, MissedReason: reason}}
}

// Вызов, принятие с одной из вкладок, разговор и hangup.
func TestSignalingInviteAcceptHangup(t *testing.T) {
	e := newSigEnv(t, nil)

	// Вызов: вызываемому — call.ring на все соединения, звонящему —
	// call.state (ringing); сводки нет.
	id := e.invite(t, 20, 1, "c1")
	log := e.pub.take()
	wantSent(t, log, "u2: RingStarted", "c1: StateView{ringing}")
	ring := log[0].event.(call.RingStarted)
	if ring.CallID != id || ring.ChatID != 20 || ring.From.ID != 1 || ring.From.Name != "user 1" ||
		!ring.ExpiresAt.Equal(now.Add(call.RingTimeout)) {
		t.Errorf("call.ring = %+v", ring)
	}
	if st := log[1].event.(call.StateView); st.Room.ID != id || !st.Room.StartedAt.Equal(now) || len(st.Room.Peers) != 1 {
		t.Errorf("caller call.state = %+v", st)
	}

	// ready вызываемого: вызов звонит, в сводках его нет.
	calls, ringing, err := e.sig.UserReady(ctxTest, 2)
	if err != nil || len(calls) != 0 || len(ringing) != 1 || ringing[0].CallID != id || ringing[0].From.ID != 1 ||
		!ringing[0].ExpiresAt.Equal(ring.ExpiresAt) {
		t.Errorf("UserReady(callee) = %+v, %+v, %v", calls, ringing, err)
	}
	if _, ringing, _ := e.sig.UserReady(ctxTest, 1); len(ringing) != 0 {
		t.Errorf("caller ready.ringing = %+v", ringing)
	}

	// Чужой не принимает; ошибка — без кадров.
	if err := e.accept(id, 3, "c3"); !errors.Is(err, call.ErrNotCallee) {
		t.Errorf("Accept by stranger = %v, want ErrNotCallee", err)
	}
	wantSent(t, e.pub.take())

	// Принятие с вкладки c2: звонящему — peer.joined и call.state (active),
	// другим вкладкам вызываемого — answered_elsewhere, принявшей — call.state,
	// затем сводка участникам чата.
	e.clock.advance(5 * time.Second)
	if err := e.accept(id, 2, "c2"); err != nil {
		t.Fatal(err)
	}
	log = e.pub.take()
	wantSent(t, log,
		"c1: PeerJoined", "c1: StateView", "u2-c2: CallEnded{answered_elsewhere}", "c2: StateView",
		members+": SummaryChanged{2}")
	callerState := log[1].event.(call.StateView)
	if callerState.Room.State != call.StateActive || !callerState.Room.StartedAt.Equal(now.Add(5*time.Second)) ||
		callerState.Self == "" || len(callerState.Room.Peers) != 2 {
		t.Errorf("caller active call.state = %+v", callerState)
	}
	if st := log[3].event.(call.StateView); st.Self == callerState.Self || st.Room.State != call.StateActive {
		t.Errorf("callee call.state = %+v", st)
	}

	// Вторая вкладка опоздала.
	if err := e.accept(id, 2, "c3"); !errors.Is(err, call.ErrCallEnded) {
		t.Errorf("late Accept = %v, want ErrCallEnded", err)
	}
	wantSent(t, e.pub.take())
	if _, ringing, _ := e.sig.UserReady(ctxTest, 2); len(ringing) != 0 {
		t.Errorf("ringing after accept = %+v", ringing)
	}

	// Положил трубку звонящий: обоим hangup, сводка null, call_ended от него.
	e.clock.advance(75 * time.Second)
	if err := e.sig.Leave(ctxTest, "c1", id); err != nil {
		t.Fatal(err)
	}
	log = e.pub.take()
	wantSent(t, log, "c1,c2: PeerLeft{left}", "c1,c2: CallEnded{hangup}", members+": SummaryChanged{null}")
	if ev := log[1].event.(call.CallEnded); !ev.HasConversation() || ev.Duration != 75*time.Second {
		t.Errorf("hangup = %+v", ev)
	}
	e.wantRecords(t, record{20, 1, chat.SystemEvent{Type: chat.EventCallEnded, DurationSec: 75}})
}

func TestSignalingDecline(t *testing.T) {
	e := newSigEnv(t, nil)
	id := e.invite(t, 20, 1, "c1")
	e.pub.take()

	if err := e.sig.Decline(ctxTest, "c1", 1, id); !errors.Is(err, call.ErrNotCallee) {
		t.Errorf("Decline by caller = %v, want ErrNotCallee", err)
	}
	if err := e.sig.Decline(ctxTest, "c2", 2, id); err != nil {
		t.Fatal(err)
	}
	// Звонящему — declined, другим вкладкам вызываемого — declined_elsewhere,
	// отклонившей — ничего (только ack); сводки нет.
	wantSent(t, e.pub.take(), "c1: CallEnded{declined}", "u2-c2: CallEnded{declined_elsewhere}")
	e.wantRecords(t, missed(20, 1, chat.MissedDeclined))

	if err := e.sig.Decline(ctxTest, "c2", 2, id); !errors.Is(err, call.ErrCallEnded) {
		t.Errorf("second Decline = %v, want ErrCallEnded", err)
	}
	if err := e.accept(id, 2, "c2"); !errors.Is(err, call.ErrCallEnded) {
		t.Errorf("Accept declined = %v, want ErrCallEnded", err)
	}
}

func TestSignalingCancel(t *testing.T) {
	e := newSigEnv(t, nil)
	id := e.invite(t, 20, 1, "c1")
	e.pub.take()

	if err := e.sig.Cancel(ctxTest, 2, id); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("Cancel by callee = %v, want ErrNotInCall", err)
	}
	if err := e.sig.Cancel(ctxTest, 1, id); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1: CallEnded{cancelled}", "u2: CallEnded{cancelled}")
	e.wantRecords(t, missed(20, 1, chat.MissedCancelled))

	// call.leave звонящего во время вызова — тоже отмена.
	id = e.invite(t, 20, 1, "c1")
	e.pub.take()
	if err := e.sig.Leave(ctxTest, "c1", id); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "c1: PeerLeft{left}", "c1: CallEnded{cancelled}", "u2: CallEnded{cancelled}")
	e.wantRecords(t, missed(20, 1, chat.MissedCancelled))
}

// Таймаут вызова — в общей уборке Sweep.
func TestSignalingRingTimeout(t *testing.T) {
	e := newSigEnv(t, nil)
	e.invite(t, 20, 1, "c1")
	e.pub.take()

	e.clock.advance(call.RingTimeout - time.Second)
	e.sig.Sweep(ctxTest)
	wantSent(t, e.pub.take())

	e.clock.advance(time.Second)
	e.sig.Sweep(ctxTest)
	wantSent(t, e.pub.take(), "c1: CallEnded{no_answer}", "u2: CallEnded{no_answer}")
	e.wantRecords(t, missed(20, 1, chat.MissedNoAnswer))
}

// Таймаут вызова задаётся опцией сервиса.
func TestSignalingRingTimeoutOption(t *testing.T) {
	pub, clk, members, records := &fakePub{}, &clock{t: now}, &fakeMembers{}, &fakeRecords{}
	svc, err := calluc.NewService(calluc.Deps{
		Rooms: memory.NewCallStore(), Chats: fakeChats{}, Members: members, Users: fakeUsers{},
		Now: clk.now, RingTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	sig, err := calluc.NewSignaling(calluc.SignalingDeps{
		Calls: svc, Events: pub, Members: members, UserChats: members, Records: records,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sig.Invite(ctxTest, calluc.InviteRequest{ChatID: 20, UserID: 1, Conn: "c1"}); err != nil {
		t.Fatal(err)
	}
	if ring := pub.take()[0].event.(call.RingStarted); !ring.ExpiresAt.Equal(now.Add(time.Second)) {
		t.Errorf("expires_at = %v", ring.ExpiresAt)
	}
	clk.advance(time.Second)
	sig.Sweep(ctxTest)
	wantSent(t, pub.take(), "c1: CallEnded{no_answer}", "u2: CallEnded{no_answer}")
}

// Звонящий оборвался во время вызова и не вернулся за ReconnectGrace —
// вызов отменён.
func TestSignalingRingingCallerLost(t *testing.T) {
	e := newSigEnv(t, nil)
	e.invite(t, 20, 1, "c1")
	e.pub.take()

	e.sig.ConnectionLost(ctxTest, "c1")
	wantSent(t, e.pub.take())
	e.clock.advance(call.ReconnectGrace)
	e.sig.Sweep(ctxTest)
	wantSent(t, e.pub.take(), "u2: CallEnded{cancelled}")
	e.wantRecords(t, missed(20, 1, chat.MissedCancelled))
}

func TestSignalingInviteBusy(t *testing.T) {
	e := newSigEnv(t, nil)
	e.invite(t, 20, 1, "c1")

	// Занят сам звонящий (исходящий или входящий вызов) или чат — error busy,
	// ничего не меняется.
	for _, tc := range []struct {
		chatID, userID int64
		conn           string
	}{{21, 1, "c1"}, {22, 2, "c2"}, {20, 2, "c2"}} {
		if _, err := e.sig.Invite(ctxTest, calluc.InviteRequest{ChatID: tc.chatID, UserID: tc.userID, Conn: call.ConnID(tc.conn)}); !errors.Is(err, call.ErrBusy) {
			t.Errorf("Invite(chat %d, user %d) = %v, want ErrBusy", tc.chatID, tc.userID, err)
		}
	}
	e.pub.take()
	e.wantRecords(t)

	// Занят вызываемый (у 2 — входящий вызов): звонящему ack и сразу
	// call.ended {busy} без call.state, вызываемому ничего, его (звонящего)
	// групповой звонок не тронут, в чат — call_missed {busy}.
	e.join(t, 10, 3, "c3")
	e.join(t, 10, 4, "c4")
	e.pub.take()
	id, err := e.sig.Invite(ctxTest, calluc.InviteRequest{ChatID: 22, UserID: 3, Conn: "c3"})
	if err != nil || id == (call.ID{}) {
		t.Fatalf("Invite busy callee = %v, %v", id, err)
	}
	log := e.pub.take()
	wantSent(t, log, "c3: CallEnded{busy}")
	if ev := log[0].event.(call.CallEnded); ev.CallID != id || ev.ChatID != 22 {
		t.Errorf("busy = %+v", ev)
	}
	e.wantRecords(t, missed(22, 3, chat.MissedBusy))
	if calls, _, _ := e.sig.UserReady(ctxTest, 3); len(calls) != 1 || calls[0].Count() != 2 {
		t.Errorf("caller's group call touched: %+v", calls)
	}
}

// Вызываемый в активном звонке: вызов звонит, принятие выводит его оттуда
// (события прежней комнаты — первыми).
func TestSignalingAcceptFromActiveCall(t *testing.T) {
	e := newSigEnv(t, nil)
	e.join(t, 10, 2, "c2")
	e.join(t, 10, 3, "c3")
	e.pub.take()

	id := e.invite(t, 20, 1, "c1")
	wantSent(t, e.pub.take(), "u2: RingStarted", "c1: StateView{ringing}")
	if err := e.accept(id, 2, "c2"); err != nil {
		t.Fatal(err)
	}
	log := e.pub.take()
	wantSent(t, log,
		"c2,c3: PeerLeft{left}",
		"c1: PeerJoined", "c1: StateView", "u2-c2: CallEnded{answered_elsewhere}", "c2: StateView",
		members+": SummaryChanged{1}", members+": SummaryChanged{2}")
	if s := log[5].event.(call.SummaryChanged); s.ChatID != 10 {
		t.Errorf("first summary = %+v", s)
	}
	if s := log[6].event.(call.SummaryChanged); s.ChatID != 20 || s.Summary.Kind != call.KindDirect {
		t.Errorf("second summary = %+v", s)
	}
}

// Звонящий в активном звонке выходит из него при вызове.
func TestSignalingInviteFromActiveCall(t *testing.T) {
	e := newSigEnv(t, nil)
	e.join(t, 10, 1, "c1")
	e.join(t, 10, 3, "c3")
	e.pub.take()

	e.invite(t, 20, 1, "c1")
	log := e.pub.take()
	wantSent(t, log, "c1,c3: PeerLeft{left}", "u2: RingStarted", "c1: StateView{ringing}", members+": SummaryChanged{1}")
	if s := log[3].event.(call.SummaryChanged); s.ChatID != 10 {
		t.Errorf("summary = %+v", s)
	}
}

func TestSignalingInviteErrors(t *testing.T) {
	e := newSigEnv(t, nil)
	for _, tc := range []struct {
		chatID, userID int64
		want           error
	}{
		{10, 1, call.ErrNotDirect},
		{99, 1, chat.ErrChatNotFound},
		{20, 9, chat.ErrNotMember},
	} {
		if _, err := e.sig.Invite(ctxTest, calluc.InviteRequest{ChatID: tc.chatID, UserID: tc.userID, Conn: "c1"}); !errors.Is(err, tc.want) {
			t.Errorf("Invite(chat %d, user %d) = %v, want %v", tc.chatID, tc.userID, err, tc.want)
		}
	}
	if err := e.accept(call.ID{9}, 2, "c2"); !errors.Is(err, call.ErrCallEnded) {
		t.Errorf("Accept unknown = %v, want ErrCallEnded", err)
	}
	if err := e.sig.Cancel(ctxTest, 1, call.ID{9}); !errors.Is(err, call.ErrCallEnded) {
		t.Errorf("Cancel unknown = %v, want ErrCallEnded", err)
	}
	wantSent(t, e.pub.take())
}

// Остановка сервера закрывает и неотвеченный вызов: обоим ended, в чат —
// call_missed {no_answer}.
func TestSignalingShutdownRinging(t *testing.T) {
	e := newSigEnv(t, nil)
	e.invite(t, 20, 1, "c1")
	e.pub.take()
	if err := e.sig.Shutdown(ctxTest); err != nil {
		t.Fatal(err)
	}
	log := e.pub.take()
	wantSent(t, log, "c1: CallEnded{ended}", "u2: CallEnded{ended}")
	if ev := log[0].event.(call.CallEnded); ev.HasConversation() {
		t.Errorf("unanswered call must have no duration: %+v", ev)
	}
	e.wantRecords(t, missed(20, 1, chat.MissedNoAnswer))
	if _, err := e.sig.Invite(ctxTest, calluc.InviteRequest{ChatID: 20, UserID: 1, Conn: "c1"}); !errors.Is(err, call.ErrUnavailable) {
		t.Errorf("Invite after shutdown = %v, want ErrUnavailable", err)
	}
}

// Звонящий оборвался во время вызова и вернулся (call.join): call.state
// ringing, вызов продолжает звонить, затем принятие — как обычно.
func TestSignalingCallerRejoinsRinging(t *testing.T) {
	e := newSigEnv(t, nil)
	id := e.invite(t, 20, 1, "c1")
	e.sig.ConnectionLost(ctxTest, "c1")
	e.pub.take()

	rejoined, _ := e.join(t, 20, 1, "c1b")
	if rejoined != id {
		t.Fatalf("rejoined %v, want %v", rejoined, id)
	}
	wantSent(t, e.pub.take(), "c1b: StateView{ringing}")
	if _, ringing, _ := e.sig.UserReady(ctxTest, 2); len(ringing) != 1 {
		t.Errorf("call must still ring: %+v", ringing)
	}
	if _, err := e.sig.Join(ctxTest, calluc.JoinRequest{ChatID: 20, UserID: 2, Conn: "c2"}); !errors.Is(err, call.ErrCallNotActive) {
		t.Errorf("callee join = %v, want ErrCallNotActive", err)
	}

	if err := e.accept(id, 2, "c2"); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(),
		"c1b: PeerJoined", "c1b: StateView", "u2-c2: CallEnded{answered_elsewhere}", "c2: StateView",
		members+": SummaryChanged{2}")
}

// Вызов приняли, пока звонящий был без связи, а он не вернулся: call.ended
// {ended} без длительности, в чат — call_missed {cancelled}.
func TestSignalingAcceptWhileCallerLost(t *testing.T) {
	e := newSigEnv(t, nil)
	id := e.invite(t, 20, 1, "c1")
	e.sig.ConnectionLost(ctxTest, "c1")
	e.pub.take()

	e.clock.advance(5 * time.Second)
	if err := e.accept(id, 2, "c2"); err != nil {
		t.Fatal(err)
	}
	wantSent(t, e.pub.take(), "u2-c2: CallEnded{answered_elsewhere}", "c2: StateView", members+": SummaryChanged{2}")

	e.clock.advance(call.ReconnectGrace)
	e.sig.Sweep(ctxTest)
	log := e.pub.take()
	wantSent(t, log, "c2: PeerLeft{lost}", "c2: CallEnded{ended}", members+": SummaryChanged{null}")
	if ev := log[1].event.(call.CallEnded); ev.HasConversation() {
		t.Errorf("call.ended must have no duration: %+v", ev)
	}
	e.wantRecords(t, missed(20, 1, chat.MissedCancelled))
}

// Вызов приняли, пока звонящий был без связи, и вызываемый положил трубку до
// его возвращения: call.ended {hangup} без длительности, call_missed {cancelled}.
func TestSignalingHangupWhileCallerLost(t *testing.T) {
	e := newSigEnv(t, nil)
	id := e.invite(t, 20, 1, "c1")
	e.sig.ConnectionLost(ctxTest, "c1")
	e.clock.advance(5 * time.Second)
	if err := e.accept(id, 2, "c2"); err != nil {
		t.Fatal(err)
	}
	e.pub.take()

	e.clock.advance(10 * time.Second)
	if err := e.sig.Leave(ctxTest, "c2", id); err != nil {
		t.Fatal(err)
	}
	log := e.pub.take()
	wantSent(t, log, "c2: PeerLeft{left}", "c2: CallEnded{hangup}", members+": SummaryChanged{null}")
	if ev := log[1].event.(call.CallEnded); ev.HasConversation() {
		t.Errorf("call.ended must have no duration: %+v", ev)
	}
	e.wantRecords(t, missed(20, 1, chat.MissedCancelled))
}
