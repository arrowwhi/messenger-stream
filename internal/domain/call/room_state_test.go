package call_test

import (
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
)

func TestShouldCloseAndLeaveEndReason(t *testing.T) {
	tests := []struct {
		name   string
		room   *call.Room
		close  bool
		reason call.EndReason
	}{
		{"group with user", newRoom(user("a", 1), guest("g")), false, call.EndEnded},
		{"group with guests only", newRoom(guest("g")), true, call.EndEnded},
		{"empty group", newRoom(), true, call.EndEnded},
		{
			"active direct with two",
			&call.Room{Kind: call.KindDirect, State: call.StateActive, Peers: []call.Peer{user("a", 1), user("b", 2)}},
			false, call.EndHangup,
		},
		{
			"active direct with one",
			&call.Room{Kind: call.KindDirect, State: call.StateActive, Peers: []call.Peer{user("a", 1)}},
			true, call.EndHangup,
		},
		{
			"ringing direct with caller",
			&call.Room{Kind: call.KindDirect, State: call.StateRinging, Peers: []call.Peer{user("a", 1)}},
			false, call.EndCancelled,
		},
		{"empty ringing direct", &call.Room{Kind: call.KindDirect, State: call.StateRinging}, true, call.EndCancelled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.room.ShouldClose(); got != tt.close {
				t.Errorf("ShouldClose = %v, want %v", got, tt.close)
			}
			if got := tt.room.LeaveEndReason(); got != tt.reason {
				t.Errorf("LeaveEndReason = %q, want %q", got, tt.reason)
			}
		})
	}
}

func TestRoomSnapshotIsACopy(t *testing.T) {
	start := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	r := newRoom(user("a", 1), guest("g"))
	r.Title, r.StartedAt, r.ActiveSince, r.ScreenPeerID = "Друзья", start, start, "a"
	r.GuestLink = &call.GuestLink{Token: "tok"}

	s := r.Snapshot()
	if s.ChatID != 10 || s.Title != "Друзья" || !s.StartedAt.Equal(start) || s.ScreenPeerID != "a" || len(s.Peers) != 2 {
		t.Fatalf("Snapshot = %+v", s)
	}
	s.Peers[0].Name = "changed"
	s.GuestLink.Token = "changed"
	if r.Peers[0].Name == "changed" || r.GuestLink.Token == "changed" {
		t.Error("Snapshot shares memory with the room")
	}

	sum := s.Summary()
	if sum.Count() != 2 || sum.ChatID != 10 || !sum.StartedAt.Equal(start) || !sum.Participants[1].IsGuest {
		t.Errorf("Snapshot.Summary = %+v", sum)
	}
	if (&call.Room{}).Snapshot().GuestLink != nil {
		t.Error("room without a link must give a nil GuestLink")
	}
}

func TestLostEndReasonAndMissed(t *testing.T) {
	ringing := &call.Room{Kind: call.KindDirect, State: call.StateRinging}
	active := &call.Room{Kind: call.KindDirect, State: call.StateActive}
	if !ringing.Ringing() || active.Ringing() || newRoom().Ringing() {
		t.Error("Ringing must hold only for an unanswered direct call")
	}
	if ringing.LostEndReason() != call.EndCancelled || active.LostEndReason() != call.EndEnded ||
		newRoom().LostEndReason() != call.EndEnded {
		t.Error("LostEndReason: ringing → cancelled, otherwise ended")
	}
	if (call.CallEnded{Reason: call.EndEnded, Missed: true}).HasConversation() {
		t.Error("an unanswered call closed with ended has no conversation")
	}
	if !(call.CallEnded{Reason: call.EndHangup}).HasConversation() {
		t.Error("hangup has a conversation")
	}
}
