package memory

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

const (
	directD int64 = 400
	directE int64 = 500
)

// invite звонит из личного чата chatID: звонящий caller с соединения conn,
// вызываемый callee; срок вызова — RingTimeout от now.
func invite(s *CallStore, chatID, caller, callee int64, conn string, now time.Time) (call.JoinResult, error) {
	return s.Invite(call.InviteInput{
		ChatID:   chatID,
		CalleeID: callee,
		Peer: call.Peer{
			ID: call.PeerID(conn + "-p"), UserID: caller, Name: fmt.Sprint(caller), ConnID: call.ConnID(conn), MicAvailable: true,
		},
		From:          user.User{ID: caller, Name: fmt.Sprint(caller)},
		Now:           now,
		RingExpiresAt: now.Add(call.RingTimeout),
		NewCallID:     callID(byte(chatID / 100)),
	})
}

func mustInvite(t *testing.T, s *CallStore, chatID, caller, callee int64, conn string) call.JoinResult {
	t.Helper()
	res, err := invite(s, chatID, caller, callee, conn, t0)
	if err != nil {
		t.Fatalf("Invite(chat %d, %d → %d): %v", chatID, caller, callee, err)
	}
	return res
}

func accept(s *CallStore, id call.ID, userID int64, conn string, now time.Time) (call.JoinResult, error) {
	return s.Accept(id, call.Peer{
		ID: call.PeerID(conn + "-p"), UserID: userID, Name: fmt.Sprint(userID), ConnID: call.ConnID(conn), MicAvailable: true,
	}, now)
}

func endedOf(t *testing.T, events []call.Event) call.CallEnded {
	t.Helper()
	ev, ok := events[len(events)-1].(call.CallEnded)
	if !ok {
		t.Fatalf("last event = %T, want CallEnded", events[len(events)-1])
	}
	return ev
}

func TestInviteCreatesRingingRoom(t *testing.T) {
	s := NewCallStore()
	res := mustInvite(t, s, directC, 1, 2, "c1")
	wantKinds(t, res.Events, "RingStarted")
	ring := res.Events[0].(call.RingStarted)
	if ring.CallID != callID(3) || ring.ChatID != directC || ring.CallerID != 1 || ring.CalleeID != 2 ||
		ring.From.ID != 1 || !ring.ExpiresAt.Equal(t0.Add(call.RingTimeout)) {
		t.Errorf("RingStarted = %+v", ring)
	}
	if res.Room == nil || res.Room.State != call.StateRinging || res.Room.CallerID != 1 || res.Room.CalleeID != 2 ||
		len(res.Room.Peers) != 1 || res.Self.UserID != 1 || !res.Room.StartedAt.Equal(t0) {
		t.Fatalf("ringing room = %+v, self %+v", res.Room, res.Self)
	}
	if got := s.Summaries([]int64{directC}); len(got) != 0 {
		t.Errorf("ringing call must not be in summaries: %+v", got)
	}
	if got := s.Ringing(2); len(got) != 1 || got[0].ID != callID(3) {
		t.Errorf("Ringing(callee) = %+v", got)
	}
	if got := s.Ringing(1); len(got) != 0 {
		t.Errorf("Ringing(caller) = %+v", got)
	}
	checkIndexes(t, s)
}

func TestAcceptAndHangup(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")

	if _, err := accept(s, callID(3), 3, "c3", t0); !errors.Is(err, call.ErrNotCallee) {
		t.Errorf("Accept by stranger = %v, want ErrNotCallee", err)
	}
	if _, err := accept(s, callID(3), 1, "c1b", t0); !errors.Is(err, call.ErrNotCallee) {
		t.Errorf("Accept by caller = %v, want ErrNotCallee", err)
	}

	at := t0.Add(10 * time.Second)
	res, err := accept(s, callID(3), 2, "c2", at)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerJoined,CallAccepted")
	if acc := res.Events[1].(call.CallAccepted); acc.Conn != "c2" || acc.CalleeID != 2 || acc.CallerID != 1 {
		t.Errorf("CallAccepted = %+v", acc)
	}
	if res.Room.State != call.StateActive || !res.Room.StartedAt.Equal(at) || len(res.Room.Peers) != 2 {
		t.Errorf("accepted room = %+v", res.Room)
	}
	if got := s.Ringing(2); len(got) != 0 {
		t.Errorf("Ringing after accept = %+v", got)
	}
	if got := s.Summaries([]int64{directC}); len(got) != 1 || !got[0].StartedAt.Equal(at) {
		t.Errorf("summaries after accept = %+v", got)
	}
	checkIndexes(t, s)

	// Вторая вкладка опоздала.
	if _, err := accept(s, callID(3), 2, "c2b", at); !errors.Is(err, call.ErrCallEnded) {
		t.Errorf("second Accept = %v, want ErrCallEnded", err)
	}
	if _, err := s.Decline(callID(3), 2, "c2b", at); !errors.Is(err, call.ErrCallEnded) {
		t.Errorf("Decline accepted = %v, want ErrCallEnded", err)
	}
	if _, err := s.Cancel(callID(3), 1, at); !errors.Is(err, call.ErrCallEnded) {
		t.Errorf("Cancel accepted = %v, want ErrCallEnded", err)
	}

	// Положил трубку вызываемый: hangup с длительностью от принятия.
	out, err := s.Leave("c2", callID(3), at.Add(75*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, out.Events, "PeerLeft,CallEnded")
	ev := endedOf(t, out.Events)
	if ev.Reason != call.EndHangup || ev.Missed || ev.Duration != 75*time.Second || ev.LastUserID != 2 ||
		ev.CallerID != 1 || ev.CalleeID != 2 || !ev.HasConversation() {
		t.Errorf("hangup = %+v", ev)
	}
	checkIndexes(t, s)
	if len(s.rooms) != 0 {
		t.Errorf("rooms left: %d", len(s.rooms))
	}
}

func TestAcceptLeavesCalleeActiveCall(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 2, "c2")
	mustJoin(t, s, groupA, 3, "c3")
	mustInvite(t, s, directC, 1, 2, "c1")

	// Вызываемый в активном звонке: вызов звонит как обычно, принятие
	// выводит его из группы (её события — первыми).
	res, err := accept(s, callID(3), 2, "c2", t0)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,PeerJoined,CallAccepted")
	if left := res.Events[0].(call.PeerLeft); left.CallID != callID(1) || left.Reason != call.LeftByUser {
		t.Errorf("left = %+v", left)
	}
	if snap, _ := s.SnapshotByChat(groupA); len(snap.Peers) != 1 {
		t.Errorf("group after accept = %+v", snap)
	}
	checkIndexes(t, s)
}

func TestInviteLeavesCallerActiveCall(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 3, "c3")
	res := mustInvite(t, s, directC, 1, 2, "c1")
	wantKinds(t, res.Events, "PeerLeft,RingStarted")
	if left := res.Events[0].(call.PeerLeft); left.CallID != callID(1) || left.Peer.UserID != 1 {
		t.Errorf("left = %+v", left)
	}
	checkIndexes(t, s)
}

func TestDecline(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")
	if _, err := s.Decline(callID(3), 1, "c1", t0); !errors.Is(err, call.ErrNotCallee) {
		t.Errorf("Decline by caller = %v, want ErrNotCallee", err)
	}
	res, err := s.Decline(callID(3), 2, "c2", t0.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "CallEnded")
	ev := endedOf(t, res.Events)
	if ev.Reason != call.EndDeclined || !ev.Missed || ev.CalleeConn != "c2" || ev.CallerID != 1 || ev.CalleeID != 2 ||
		ev.LastUserID != 1 || len(ev.Remaining) != 1 || ev.Remaining[0].ConnID != "c1" || ev.HasConversation() {
		t.Errorf("declined = %+v", ev)
	}
	if res.Room != nil {
		t.Errorf("room after decline = %+v", res.Room)
	}
	if _, err := s.Decline(callID(3), 2, "c2", t0); !errors.Is(err, call.ErrCallEnded) {
		t.Errorf("second Decline = %v, want ErrCallEnded", err)
	}
	checkIndexes(t, s)
	if len(s.rooms) != 0 {
		t.Errorf("rooms left: %d", len(s.rooms))
	}
}

func TestCancelAndCallerLeave(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")
	if _, err := s.Cancel(callID(3), 2, t0); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("Cancel by callee = %v, want ErrNotInCall", err)
	}
	res, err := s.Cancel(callID(3), 1, t0)
	if err != nil {
		t.Fatal(err)
	}
	ev := endedOf(t, res.Events)
	if ev.Reason != call.EndCancelled || !ev.Missed || len(ev.Remaining) != 1 || ev.LastUserID != 1 {
		t.Errorf("cancelled = %+v", ev)
	}
	checkIndexes(t, s)

	// call.leave звонящего в ringing — тоже отмена.
	mustInvite(t, s, directC, 1, 2, "c1")
	out, err := s.Leave("c1", callID(3), t0)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, out.Events, "PeerLeft,CallEnded")
	if ev := endedOf(t, out.Events); ev.Reason != call.EndCancelled || !ev.Missed || ev.LastUserID != 1 {
		t.Errorf("leave ringing = %+v", ev)
	}
	checkIndexes(t, s)
	if len(s.rooms) != 0 {
		t.Errorf("rooms left: %d", len(s.rooms))
	}
}

func TestExpireRinging(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")
	if _, err := invite(s, directD, 3, 4, "c3", t0.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if out := s.ExpireRinging(t0.Add(call.RingTimeout - time.Millisecond)); len(out) != 0 {
		t.Errorf("expired early: %+v", out)
	}
	out := s.ExpireRinging(t0.Add(call.RingTimeout))
	if len(out) != 1 {
		t.Fatalf("ExpireRinging = %+v", out)
	}
	ev := endedOf(t, out[0].Events)
	if ev.CallID != callID(3) || ev.Reason != call.EndNoAnswer || !ev.Missed || ev.LastUserID != 1 || ev.CalleeID != 2 {
		t.Errorf("no_answer = %+v", ev)
	}
	checkIndexes(t, s)
	if got := s.Ringing(4); len(got) != 1 {
		t.Errorf("second call must still ring: %+v", got)
	}
}

func TestExpireLostRingingCaller(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")
	s.ConnectionLost("c1", t0)
	out := s.ExpireLost(t0.Add(call.ReconnectGrace))
	if len(out) != 1 {
		t.Fatalf("ExpireLost = %+v", out)
	}
	wantKinds(t, out[0].Events, "PeerLeft,CallEnded")
	if ev := endedOf(t, out[0].Events); ev.Reason != call.EndCancelled || !ev.Missed || ev.LastUserID != 1 {
		t.Errorf("lost caller = %+v", ev)
	}
	checkIndexes(t, s)
}

func TestInviteBusy(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")

	// У звонящего уже есть исходящий вызов, у вызываемого — входящий: error busy.
	if _, err := invite(s, directD, 1, 3, "c1", t0); !errors.Is(err, call.ErrBusy) {
		t.Errorf("caller with outgoing = %v, want ErrBusy", err)
	}
	if _, err := invite(s, directE, 2, 3, "c2", t0); !errors.Is(err, call.ErrBusy) {
		t.Errorf("caller with incoming = %v, want ErrBusy", err)
	}
	// В чате уже идёт вызов.
	if _, err := invite(s, directC, 2, 1, "c2", t0); !errors.Is(err, call.ErrBusy) {
		t.Errorf("chat with a call = %v, want ErrBusy", err)
	}

	// Вызываемый занят (входящий у 2, исходящий у 1): звонящему — CallEnded
	// {busy}, комнаты нет, его текущий звонок не тронут.
	mustJoin(t, s, groupA, 3, "c3")
	mustJoin(t, s, groupA, 4, "c4")
	for _, callee := range []int64{2, 1} {
		res, err := invite(s, directD, 3, callee, "c3", t0)
		if err != nil {
			t.Fatalf("busy callee %d: %v", callee, err)
		}
		wantKinds(t, res.Events, "CallEnded")
		ev := endedOf(t, res.Events)
		if res.Room != nil || ev.Reason != call.EndBusy || !ev.Missed || ev.CallerID != 3 || ev.CalleeID != callee ||
			ev.ChatID != directD || len(ev.Remaining) != 1 || ev.Remaining[0].ConnID != "c3" {
			t.Errorf("busy callee %d = %+v (room %+v)", callee, ev, res.Room)
		}
		if _, ok := s.SnapshotByChat(directD); ok {
			t.Error("busy invite must not create a room")
		}
		if snap, _ := s.SnapshotByChat(groupA); len(snap.Peers) != 2 {
			t.Errorf("caller's call touched: %+v", snap)
		}
	}
	checkIndexes(t, s)
}

func TestInviteActiveCalleeRings(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 2, "c2")
	res := mustInvite(t, s, directC, 1, 2, "c1")
	wantKinds(t, res.Events, "RingStarted")
	checkIndexes(t, s)
}

func TestCloseAllRinging(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")
	out := s.CloseAll(call.EndEnded, t0)
	if len(out) != 1 {
		t.Fatalf("CloseAll = %+v", out)
	}
	if ev := endedOf(t, out[0].Events); !ev.Missed || ev.HasConversation() || ev.CalleeID != 2 {
		t.Errorf("closed ringing = %+v", ev)
	}
	checkIndexes(t, s)
}

// Звонящий вернулся в свой вызов после обрыва: место заменяется, вызов
// продолжает звонить; другим вход в ringing закрыт.
func TestCallerRejoinsRinging(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")
	s.ConnectionLost("c1", t0)

	in := call.JoinInput{ChatID: directC, Kind: call.KindDirect, Peer: directPeer(1, "c1b"), Now: t0.Add(time.Second), NewCallID: callID(9)}
	res, err := s.Join(in)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,PeerJoined")
	if left := res.Events[0].(call.PeerLeft); left.Reason != call.LeftReplaced || left.Peer.ID != "c1-p" {
		t.Errorf("left = %+v", left)
	}
	if res.Room == nil || res.Room.State != call.StateRinging || res.Room.ID != callID(3) || len(res.Room.Peers) != 1 {
		t.Fatalf("room after rejoin = %+v", res.Room)
	}
	if got := s.Ringing(2); len(got) != 1 {
		t.Errorf("call must still ring: %+v", got)
	}
	if got := s.Summaries([]int64{directC}); len(got) != 0 {
		t.Errorf("summaries = %+v", got)
	}
	in.Peer = directPeer(2, "c2")
	if _, err := s.Join(in); !errors.Is(err, call.ErrCallNotActive) {
		t.Errorf("callee join ringing = %v, want ErrCallNotActive", err)
	}
	checkIndexes(t, s)

	acc, err := accept(s, callID(3), 2, "c2", t0.Add(2*time.Second))
	if err != nil || acc.Room.State != call.StateActive {
		t.Fatalf("Accept after rejoin = %+v, %v", acc.Room, err)
	}
	if out := s.ExpireLost(t0.Add(time.Hour)); len(out) != 0 {
		t.Errorf("nothing to expire: %+v", out)
	}
	checkIndexes(t, s)
}

// Вызов приняли, пока звонящий был без связи, и он не вернулся: разговора не
// было — CallEnded{ended, Missed, MissedReason: cancelled}.
func TestAcceptWhileCallerLost(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")
	s.ConnectionLost("c1", t0)
	if _, err := accept(s, callID(3), 2, "c2", t0.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	out := s.ExpireLost(t0.Add(call.ReconnectGrace))
	if len(out) != 1 {
		t.Fatalf("ExpireLost = %+v", out)
	}
	wantKinds(t, out[0].Events, "PeerLeft,CallEnded")
	ev := endedOf(t, out[0].Events)
	if ev.Reason != call.EndEnded || !ev.Missed || ev.Ringing || ev.MissedReason != call.EndCancelled ||
		ev.HasConversation() || len(ev.Remaining) != 1 || ev.Remaining[0].UserID != 2 {
		t.Errorf("lost before answer = %+v", ev)
	}
	checkIndexes(t, s)

	// Обрыв после принятия — обычный конец с ended.
	mustInvite(t, s, directC, 1, 2, "c1")
	if _, err := accept(s, callID(3), 2, "c2", t0); err != nil {
		t.Fatal(err)
	}
	s.ConnectionLost("c1", t0.Add(time.Second))
	out = s.ExpireLost(t0.Add(time.Second + call.ReconnectGrace))
	if ev := endedOf(t, out[0].Events); ev.Missed || !ev.HasConversation() {
		t.Errorf("lost after answer = %+v", ev)
	}
}

// Вызов приняли, пока звонящий был без связи, и вызываемый положил трубку
// раньше, чем звонящий вернулся: hangup без разговора.
func TestHangupWhileCallerLostBeforeAnswer(t *testing.T) {
	s := NewCallStore()
	mustInvite(t, s, directC, 1, 2, "c1")
	s.ConnectionLost("c1", t0)
	if _, err := accept(s, callID(3), 2, "c2", t0.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	res, err := s.Leave("c2", callID(3), t0.Add(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,CallEnded")
	ev := endedOf(t, res.Events)
	if ev.Reason != call.EndHangup || !ev.Missed || ev.Ringing || ev.MissedReason != call.EndCancelled || ev.HasConversation() {
		t.Errorf("hangup before caller returned = %+v", ev)
	}
	checkIndexes(t, s)
}
