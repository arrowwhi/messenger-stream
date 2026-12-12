package memory

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

var t0 = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)

const (
	groupA  int64 = 100
	groupB  int64 = 200
	directC int64 = 300
)

func callID(n byte) call.ID { return call.ID{n} }

// joinUser входит пользователем userID с соединения conn; peer_id — "<conn>-p".
func joinUser(s *CallStore, chatID, userID int64, conn string, now time.Time) (call.JoinResult, error) {
	return s.Join(call.JoinInput{
		ChatID: chatID, Kind: call.KindGroup, Title: fmt.Sprintf("group %d", chatID),
		Peer: call.Peer{
			ID: call.PeerID(conn + "-p"), UserID: userID, Name: fmt.Sprintf("user %d", userID),
			ConnID: call.ConnID(conn), MicAvailable: true,
		},
		Now: now, NewCallID: callID(byte(chatID / 100)),
	})
}

func mustJoin(t *testing.T, s *CallStore, chatID, userID int64, conn string) call.JoinResult {
	t.Helper()
	res, err := joinUser(s, chatID, userID, conn, t0)
	if err != nil {
		t.Fatalf("Join(chat %d, user %d, %s): %v", chatID, userID, conn, err)
	}
	return res
}

func joinGuest(s *CallStore, id call.ID, peer, conn string, now time.Time) (call.JoinResult, error) {
	return s.JoinGuest(id, call.Peer{ID: call.PeerID(peer), Name: "Гость " + peer, ConnID: call.ConnID(conn), UserID: 99}, now)
}

// seedDirect заводит активный личный звонок (создание вызова — задача Б8).
func seedDirect(s *CallStore, id call.ID, chatID int64, peers ...call.Peer) {
	r := &call.Room{ID: id, ChatID: chatID, Kind: call.KindDirect, State: call.StateActive, StartedAt: t0, ActiveSince: t0}
	s.rooms[id] = r
	s.byChat[chatID] = id
	for _, p := range peers {
		s.addPeer(r, p)
	}
}

func directPeer(userID int64, conn string) call.Peer {
	return call.Peer{ID: call.PeerID(conn + "-p"), UserID: userID, Name: fmt.Sprint(userID), ConnID: call.ConnID(conn)}
}

// eventKinds — имена типов событий для сравнения порядка.
func eventKinds(events []call.Event) string {
	names := make([]string, 0, len(events))
	for _, e := range events {
		names = append(names, strings.TrimPrefix(fmt.Sprintf("%T", e), "call."))
	}
	return strings.Join(names, ",")
}

func wantKinds(t *testing.T, events []call.Event, want string) {
	t.Helper()
	if got := eventKinds(events); got != want {
		t.Fatalf("events = %s, want %s", got, want)
	}
}

// checkIndexes проверяет согласованность индексов с комнатами.
func checkIndexes(t *testing.T, s *CallStore) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	users := map[int64]int{}
	conns := 0
	for id, r := range s.rooms {
		if r.ID != id || s.byChat[r.ChatID] != id {
			t.Errorf("room %v not indexed by chat", id)
		}
		if r.Count() > call.Capacity {
			t.Errorf("room %v has %d peers", id, r.Count())
		}
		if r.ShouldClose() {
			t.Errorf("room %v must have been closed: %+v", id, r.Peers)
		}
		for _, p := range r.Peers {
			key := seatKey{id, p.ID}
			if p.ConnID != "" {
				conns++
				if s.byConn[p.ConnID] != key {
					t.Errorf("peer %s: conn %s not indexed", p.ID, p.ConnID)
				}
			}
			if !p.IsGuest {
				users[p.UserID]++
				if s.byUser[p.UserID] != key {
					t.Errorf("peer %s: user %d not indexed", p.ID, p.UserID)
				}
			}
		}
	}
	for uid, n := range users {
		if n > 1 {
			t.Errorf("user %d has %d seats", uid, n)
		}
	}
	ringing := 0
	for id, r := range s.rooms {
		if r.Ringing() && r.CalleeID != 0 {
			ringing++
			if s.ringing[r.CalleeID] != id {
				t.Errorf("ringing room %v: callee %d not indexed", id, r.CalleeID)
			}
		}
	}
	for uid, id := range s.ringing {
		if r := s.rooms[id]; r == nil || !r.Ringing() || r.CalleeID != uid {
			t.Errorf("stale ringing entry: user %d → %v", uid, id)
		}
	}
	if len(s.ringing) != ringing {
		t.Errorf("ringing index %d, want %d", len(s.ringing), ringing)
	}
	if len(s.byUser) != len(users) || len(s.byConn) != conns || len(s.byChat) != len(s.rooms) {
		t.Errorf("stale index entries: byUser %d/%d, byConn %d/%d, byChat %d/%d",
			len(s.byUser), len(users), len(s.byConn), conns, len(s.byChat), len(s.rooms))
	}
}

// --- вход ---

func TestJoinGroupCreatesRoom(t *testing.T) {
	s := NewCallStore()
	res := mustJoin(t, s, groupA, 1, "c1")
	wantKinds(t, res.Events, "CallStarted,PeerJoined")

	started := res.Events[0].(call.CallStarted)
	if started.Summary.CallID != callID(1) || started.Summary.ChatID != groupA || started.Summary.Count() != 1 {
		t.Errorf("CallStarted = %+v", started)
	}
	r := res.Room
	if r == nil || r.ID != callID(1) || r.Kind != call.KindGroup || r.State != call.StateActive ||
		r.Title != "group 100" || !r.StartedAt.Equal(t0) || len(r.Peers) != 1 {
		t.Fatalf("Room = %+v", r)
	}
	if res.Self.ID != "c1-p" || !res.Self.JoinedAt.Equal(t0) || res.Self.IsGuest || res.Self.ConnID != "c1" {
		t.Errorf("Self = %+v", res.Self)
	}
	if len(res.Chat) != 0 {
		t.Errorf("Chat = %v", res.Chat)
	}

	res = mustJoin(t, s, groupA, 2, "c2")
	wantKinds(t, res.Events, "PeerJoined")
	if j := res.Events[0].(call.PeerJoined); j.CallID != callID(1) || j.ChatID != groupA || j.Peer.UserID != 2 {
		t.Errorf("PeerJoined = %+v", j)
	}
	if len(res.Room.Peers) != 2 {
		t.Errorf("room has %d peers", len(res.Room.Peers))
	}
	checkIndexes(t, s)
}

func TestJoinDirect(t *testing.T) {
	s := NewCallStore()
	in := call.JoinInput{ChatID: directC, Kind: call.KindDirect, Peer: directPeer(1, "c1"), Now: t0, NewCallID: callID(3)}
	if _, err := s.Join(in); !errors.Is(err, call.ErrCallNotFound) {
		t.Fatalf("Join direct without room = %v, want ErrCallNotFound", err)
	}
	if len(s.rooms) != 0 {
		t.Fatal("failed Join created a room")
	}

	seedDirect(s, callID(3), directC, directPeer(1, "c1"), directPeer(2, "c2"))
	in.Peer = directPeer(2, "c2b")
	res, err := s.Join(in)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,PeerJoined")
	if left := res.Events[0].(call.PeerLeft); left.Reason != call.LeftReplaced || left.Peer.ConnID != "c2" {
		t.Errorf("PeerLeft = %+v", left)
	}
	if res.Room == nil || len(res.Room.Peers) != 2 {
		t.Errorf("direct call must stay with two peers: %+v", res.Room)
	}
	checkIndexes(t, s)
}

func TestCapacity(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	mustJoin(t, s, groupA, 3, "c3")
	if _, err := joinGuest(s, callID(1), "guest-1", "g1", t0); err != nil {
		t.Fatal(err)
	}
	mustJoin(t, s, groupA, 4, "c4")
	s.ConnectionLost("c4", t0) // удерживаемое место тоже занято

	before, _ := s.Snapshot(callID(1))
	if _, err := joinUser(s, groupA, 5, "c5", t0); !errors.Is(err, call.ErrRoomFull) {
		t.Fatalf("sixth Join = %v, want ErrRoomFull", err)
	}
	if _, err := joinGuest(s, callID(1), "guest-2", "g2", t0); !errors.Is(err, call.ErrRoomFull) {
		t.Fatalf("sixth guest = %v, want ErrRoomFull", err)
	}
	after, _ := s.Snapshot(callID(1))
	if len(after.Peers) != call.Capacity || fmt.Sprint(before) != fmt.Sprint(after) {
		t.Errorf("failed Join changed the room: %+v", after)
	}

	// Пользователь в другой комнате, не вошедший в полную, остаётся на месте.
	mustJoin(t, s, groupB, 6, "c6")
	if _, err := joinUser(s, groupA, 6, "c6b", t0); !errors.Is(err, call.ErrRoomFull) {
		t.Fatalf("Join into full room = %v", err)
	}
	if seat, ok := s.Seat("c6"); !ok || seat.CallID != callID(2) {
		t.Errorf("seat in room B lost after ErrRoomFull: %+v, %v", seat, ok)
	}

	// Замена собственного места в полной комнате проходит — в том числе удерживаемого.
	if _, err := joinUser(s, groupA, 2, "c2b", t0); err != nil {
		t.Errorf("replace own seat in full room: %v", err)
	}
	if _, err := joinUser(s, groupA, 4, "c4b", t0); err != nil {
		t.Errorf("replace held seat in full room: %v", err)
	}
	if _, err := joinGuest(s, callID(1), "guest-1", "g1b", t0); err != nil {
		t.Errorf("guest replaces own seat in full room: %v", err)
	}
	checkIndexes(t, s)
}

func TestJoinReplacesSeatInSameRoom(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	if _, err := s.StartScreen("c1", callID(1)); err != nil {
		t.Fatal(err)
	}

	res := mustJoin(t, s, groupA, 1, "c1b")
	wantKinds(t, res.Events, "PeerLeft,ScreenChanged,PeerJoined")
	left := res.Events[0].(call.PeerLeft)
	if left.Reason != call.LeftReplaced || left.Peer.ID != "c1-p" || left.Peer.ConnID != "c1" {
		t.Errorf("PeerLeft = %+v", left)
	}
	if sc := res.Events[1].(call.ScreenChanged); sc.PeerID != "" {
		t.Errorf("ScreenChanged = %+v", sc)
	}
	if res.Self.ID != "c1b-p" || res.Room.ScreenPeerID != "" || len(res.Room.Peers) != 2 {
		t.Errorf("after replace: self %+v, room %+v", res.Self, res.Room)
	}
	if _, ok := s.Seat("c1"); ok {
		t.Error("old connection still has a seat")
	}

	// Повторный вход с того же соединения тоже заменяет место.
	in := call.JoinInput{
		ChatID: groupA, Kind: call.KindGroup, Now: t0, NewCallID: callID(1),
		Peer: call.Peer{ID: "fresh", UserID: 1, ConnID: "c1b"},
	}
	res, err := s.Join(in)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,PeerJoined")
	if res.Self.ID != "fresh" || len(res.Room.Peers) != 2 {
		t.Errorf("same-connection rejoin: %+v", res.Room)
	}
	checkIndexes(t, s)
}

func TestJoinOtherRoomLeavesPrevious(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")

	// В прежней комнате кто-то остаётся: только PeerLeft{left}.
	res := mustJoin(t, s, groupB, 1, "c1")
	wantKinds(t, res.Events, "PeerLeft,CallStarted,PeerJoined")
	left := res.Events[0].(call.PeerLeft)
	if left.CallID != callID(1) || left.Reason != call.LeftByUser || left.Peer.UserID != 1 {
		t.Errorf("PeerLeft = %+v", left)
	}
	if res.Events[1].(call.CallStarted).Summary.CallID != callID(2) || res.Room.ID != callID(2) {
		t.Errorf("new room events: %+v", res.Events)
	}
	if a, _ := s.SnapshotByChat(groupA); len(a.Peers) != 1 {
		t.Errorf("room A peers = %+v", a.Peers)
	}

	// Прежняя комната пустеет: её CallEnded идёт перед событиями новой.
	if _, err := joinGuest(s, callID(1), "guest", "g1", t0); err != nil {
		t.Fatal(err)
	}
	res = mustJoin(t, s, groupB, 2, "c2")
	wantKinds(t, res.Events, "PeerLeft,CallEnded,PeerJoined")
	ended := res.Events[1].(call.CallEnded)
	if ended.CallID != callID(1) || ended.Reason != call.EndEnded || ended.LastUserID != 2 ||
		len(ended.Remaining) != 1 || !ended.Remaining[0].IsGuest {
		t.Errorf("CallEnded = %+v", ended)
	}
	if _, ok := s.Snapshot(callID(1)); ok {
		t.Error("room A must be deleted")
	}
	if _, ok := s.Seat("g1"); ok {
		t.Error("remaining guest still indexed")
	}
	checkIndexes(t, s)
}

// --- выход ---

func TestLeave(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	mustJoin(t, s, groupB, 3, "c3")
	if _, err := joinGuest(s, callID(1), "guest", "g1", t0); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Leave("c1", callID(9), t0); !errors.Is(err, call.ErrCallNotFound) {
		t.Errorf("Leave unknown call = %v", err)
	}
	if _, err := s.Leave("c1", callID(2), t0); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("Leave other call = %v", err)
	}
	if _, err := s.Leave("nobody", callID(1), t0); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("Leave unknown conn = %v", err)
	}

	res, err := s.Leave("c1", callID(1), t0.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft")
	if res.Room == nil || len(res.Room.Peers) != 2 {
		t.Errorf("room after leave = %+v", res.Room)
	}

	// Последний пользователь: гость комнату не держит.
	res, err = s.Leave("c2", callID(1), t0.Add(12*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,CallEnded")
	ended := res.Events[1].(call.CallEnded)
	if ended.Reason != call.EndEnded || ended.Duration != 12*time.Minute || ended.LastUserID != 2 ||
		ended.ChatID != groupA || ended.Kind != call.KindGroup || len(ended.Remaining) != 1 || ended.Remaining[0].ID != "guest" {
		t.Errorf("CallEnded = %+v", ended)
	}
	if res.Room != nil {
		t.Errorf("closed room snapshot = %+v", res.Room)
	}
	if _, ok := s.SnapshotByChat(groupA); ok || s.ChatHistory(callID(1)) != nil {
		t.Error("closed room still visible")
	}
	checkIndexes(t, s)
}

func TestLeaveDirectHangsUp(t *testing.T) {
	s := NewCallStore()
	seedDirect(s, callID(3), directC, directPeer(1, "c1"), directPeer(2, "c2"))
	res, err := s.Leave("c1", callID(3), t0.Add(90*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,CallEnded")
	ended := res.Events[1].(call.CallEnded)
	if ended.Reason != call.EndHangup || ended.Duration != 90*time.Second || ended.LastUserID != 1 ||
		len(ended.Remaining) != 1 || ended.Remaining[0].UserID != 2 || ended.Kind != call.KindDirect {
		t.Errorf("CallEnded = %+v", ended)
	}
	if res.Room != nil || len(s.rooms) != 0 {
		t.Error("direct call must be closed")
	}
	checkIndexes(t, s)
}

// --- гости ---

func TestJoinGuest(t *testing.T) {
	s := NewCallStore()
	if _, err := joinGuest(s, callID(1), "guest", "g1", t0); !errors.Is(err, call.ErrCallNotFound) {
		t.Errorf("guest into missing room = %v", err)
	}
	seedDirect(s, callID(3), directC, directPeer(1, "c1"), directPeer(2, "c2"))
	if _, err := joinGuest(s, callID(3), "guest", "g1", t0); !errors.Is(err, call.ErrCallNotFound) {
		t.Errorf("guest into direct call = %v", err)
	}

	mustJoin(t, s, groupA, 5, "c5")
	res, err := joinGuest(s, callID(1), "guest", "g1", t0)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerJoined,ChatMessageAdded")
	if res.Self.UserID != 0 || !res.Self.IsGuest || res.Self.ID != "guest" || res.Self.ConnID != "g1" {
		t.Errorf("guest Self = %+v", res.Self)
	}
	msg := res.Events[1].(call.ChatMessageAdded).Message
	if msg.Kind != call.ChatSystem || msg.Event != call.ChatJoined || msg.PeerID != "guest" || !msg.IsGuest || msg.ID != 1 {
		t.Errorf("joined line = %+v", msg)
	}
	if len(res.Chat) != 1 {
		t.Errorf("JoinResult.Chat = %+v", res.Chat)
	}

	// Повторный вход с тем же peer_id заменяет место: замена — не вход и не
	// выход, системных строк нет.
	res, err = joinGuest(s, callID(1), "guest", "g1b", t0)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,PeerJoined")
	if len(res.Chat) != 1 || s.ChatHistory(callID(1))[0].Event != call.ChatJoined {
		t.Errorf("chat after replace = %+v", s.ChatHistory(callID(1)))
	}
	if left := res.Events[0].(call.PeerLeft); left.Reason != call.LeftReplaced || left.Peer.ConnID != "g1" {
		t.Errorf("guest PeerLeft = %+v", left)
	}
	if len(res.Room.Peers) != 2 {
		t.Errorf("room peers = %+v", res.Room.Peers)
	}

	// Выход гостя — системная строка left.
	lres, err := s.Leave("g1b", callID(1), t0)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, lres.Events, "PeerLeft,ChatMessageAdded")
	if m := lres.Events[1].(call.ChatMessageAdded).Message; m.Event != call.ChatLeft {
		t.Errorf("left line = %+v", m)
	}

	// Обрыв гостя и истечение — тоже left.
	if _, err := joinGuest(s, callID(1), "guest2", "g2", t0); err != nil {
		t.Fatal(err)
	}
	s.ConnectionLost("g2", t0)
	results := s.ExpireLost(t0.Add(call.ReconnectGrace))
	if len(results) != 1 {
		t.Fatalf("ExpireLost = %+v", results)
	}
	wantKinds(t, results[0].Events, "PeerLeft,ChatMessageAdded")
	if h := s.ChatHistory(callID(1)); len(h) != 4 || h[3].Event != call.ChatLeft {
		t.Errorf("chat = %+v", s.ChatHistory(callID(1)))
	}
	checkIndexes(t, s)
}

// --- экран, микрофон ---

func TestScreen(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	if _, err := joinGuest(s, callID(1), "guest", "g1", t0); err != nil {
		t.Fatal(err)
	}

	res, err := s.StartScreen("c1", callID(1))
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "ScreenChanged")
	if sc := res.Events[0].(call.ScreenChanged); sc.PeerID != "c1-p" || res.Room.ScreenPeerID != "c1-p" {
		t.Errorf("ScreenChanged = %+v", sc)
	}
	if res, err = s.StartScreen("c1", callID(1)); err != nil || len(res.Events) != 0 {
		t.Errorf("repeated start = %v, %v", res.Events, err)
	}
	if _, err = s.StartScreen("c2", callID(1)); !errors.Is(err, call.ErrScreenBusy) {
		t.Errorf("start while busy = %v", err)
	}
	if _, err = s.StartScreen("g1", callID(1)); !errors.Is(err, call.ErrGuestScreen) {
		t.Errorf("guest start = %v", err)
	}
	if res, err = s.StopScreen("c2", callID(1)); err != nil || len(res.Events) != 0 {
		t.Errorf("stop by non-sharer = %v, %v", res.Events, err)
	}
	if res, err = s.StopScreen("c1", callID(1)); err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "ScreenChanged")
	if res.Events[0].(call.ScreenChanged).PeerID != "" {
		t.Error("stop must clear the screen")
	}

	// Уход показывающего снимает показ.
	if _, err = s.StartScreen("c2", callID(1)); err != nil {
		t.Fatal(err)
	}
	if res, err = s.Leave("c2", callID(1), t0); err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,ScreenChanged")
}

func TestSetMedia(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	res, err := s.SetMedia("c1", callID(1), true, true)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerUpdated")
	if p := res.Events[0].(call.PeerUpdated).Peer; !p.Muted || !p.MicAvailable || !res.Room.Peers[0].Muted {
		t.Errorf("PeerUpdated = %+v", p)
	}
	if res, err = s.SetMedia("c1", callID(1), true, true); err != nil || len(res.Events) != 0 || res.Room == nil {
		t.Errorf("unchanged media = %+v, %v", res, err)
	}
	if res, _ = s.SetMedia("c1", callID(1), false, false); len(res.Events) != 1 {
		t.Errorf("mic unavailable = %+v", res.Events)
	}
	if _, err = s.SetMedia("c1", callID(2), false, false); !errors.Is(err, call.ErrCallNotFound) {
		t.Errorf("unknown call = %v", err)
	}
}

// --- чат звонка ---

func TestAppendChat(t *testing.T) {
	s := NewCallStore()
	seedDirect(s, callID(3), directC, directPeer(1, "d1"), directPeer(2, "d2"))
	if _, err := s.AppendChat("d1", callID(3), call.ClientID{1}, "привет", t0); !errors.Is(err, call.ErrChatForbidden) {
		t.Errorf("direct chat = %v", err)
	}

	mustJoin(t, s, groupA, 1, "c1")
	if _, err := s.AppendChat("c1", callID(1), call.ClientID{1}, "   ", t0); !errors.Is(err, field.ErrRequired) {
		t.Errorf("blank text = %v", err)
	}
	if _, err := s.AppendChat("c1", callID(1), call.ClientID{1}, strings.Repeat("я", 1001), t0); !errors.Is(err, field.ErrTooLong) {
		t.Errorf("long text = %v", err)
	}

	res, err := s.AppendChat("c1", callID(1), call.ClientID{1}, "  Меня слышно?  ", t0)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "ChatMessageAdded")
	if !res.Added || res.Message.Text != "Меня слышно?" || res.Message.ID != 1 || res.Message.PeerID != "c1-p" ||
		res.Message.Name != "user 1" || res.Message.Kind != call.ChatText {
		t.Errorf("ChatResult = %+v", res)
	}

	res, err = s.AppendChat("c1", callID(1), call.ClientID{1}, "Меня слышно?", t0)
	if err != nil || res.Added || len(res.Events) != 0 || res.Message.ID != 1 {
		t.Errorf("retry = %+v, %v", res, err)
	}

	hist := s.ChatHistory(callID(1))
	hist[0].Text = "changed"
	if s.ChatHistory(callID(1))[0].Text != "Меня слышно?" {
		t.Error("ChatHistory shares memory with the room")
	}

	// Чат исчезает вместе с комнатой.
	if _, err := s.Leave("c1", callID(1), t0); err != nil {
		t.Fatal(err)
	}
	if res := mustJoin(t, s, groupA, 1, "c1"); len(res.Chat) != 0 {
		t.Errorf("new room inherits chat: %+v", res.Chat)
	}
}

// --- обрыв ---

func TestConnectionLostAndExpire(t *testing.T) {
	s := NewCallStore()
	if res := s.ConnectionLost("nobody", t0); res.Room != nil || len(res.Events) != 0 {
		t.Errorf("unknown conn = %+v", res)
	}
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	if _, err := s.StartScreen("c2", callID(1)); err != nil {
		t.Fatal(err)
	}

	lostAt := t0.Add(time.Minute)
	res := s.ConnectionLost("c2", lostAt)
	wantKinds(t, res.Events, "PeerUpdated")
	p := res.Events[0].(call.PeerUpdated).Peer
	if !p.Reconnecting || !p.LostAt.Equal(lostAt) || p.ConnID != "" || len(res.Room.Peers) != 2 {
		t.Errorf("PeerUpdated = %+v", p)
	}
	if _, ok := s.Seat("c2"); ok {
		t.Error("dead connection still has a seat")
	}
	if _, err := s.Leave("c2", callID(1), lostAt); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("Leave by dead conn = %v", err)
	}
	if res := s.ConnectionLost("c2", lostAt); len(res.Events) != 0 {
		t.Error("second ConnectionLost must be a no-op")
	}
	checkIndexes(t, s)

	if out := s.ExpireLost(lostAt.Add(call.ReconnectGrace - time.Nanosecond)); len(out) != 0 {
		t.Errorf("ExpireLost before grace = %+v", out)
	}
	out := s.ExpireLost(lostAt.Add(call.ReconnectGrace))
	if len(out) != 1 {
		t.Fatalf("ExpireLost = %+v", out)
	}
	wantKinds(t, out[0].Events, "PeerLeft,ScreenChanged")
	if left := out[0].Events[0].(call.PeerLeft); left.Reason != call.LeftLost || left.Peer.UserID != 2 {
		t.Errorf("PeerLeft = %+v", left)
	}
	if out[0].Room == nil || len(out[0].Room.Peers) != 1 {
		t.Errorf("room after expire = %+v", out[0].Room)
	}

	// Последний пользователь потерян — комната закрывается.
	s.ConnectionLost("c1", lostAt)
	out = s.ExpireLost(lostAt.Add(time.Hour))
	if len(out) != 1 {
		t.Fatalf("ExpireLost = %+v", out)
	}
	wantKinds(t, out[0].Events, "PeerLeft,CallEnded")
	if e := out[0].Events[1].(call.CallEnded); e.Reason != call.EndEnded || e.LastUserID != 1 || out[0].Room != nil {
		t.Errorf("CallEnded = %+v", e)
	}
	checkIndexes(t, s)
}

func TestReconnectReplacesHeldSeat(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	s.ConnectionLost("c2", t0)

	res := mustJoin(t, s, groupA, 2, "c2b")
	wantKinds(t, res.Events, "PeerLeft,PeerJoined")
	left := res.Events[0].(call.PeerLeft)
	if left.Reason != call.LeftReplaced || left.Peer.ID != "c2-p" || left.Peer.ConnID != "" {
		t.Errorf("PeerLeft = %+v", left)
	}
	if res.Self.Reconnecting || !res.Self.LostAt.IsZero() || len(res.Room.Peers) != 2 {
		t.Errorf("rejoined = %+v", res.Room)
	}
	if out := s.ExpireLost(t0.Add(time.Hour)); len(out) != 0 {
		t.Errorf("nothing to expire after rejoin: %+v", out)
	}
	checkIndexes(t, s)
}

func TestExpireLostDirect(t *testing.T) {
	s := NewCallStore()
	seedDirect(s, callID(3), directC, directPeer(1, "c1"), directPeer(2, "c2"))
	s.ConnectionLost("c2", t0)
	out := s.ExpireLost(t0.Add(call.ReconnectGrace))
	if len(out) != 1 {
		t.Fatalf("ExpireLost = %+v", out)
	}
	wantKinds(t, out[0].Events, "PeerLeft,CallEnded")
	if e := out[0].Events[1].(call.CallEnded); e.Reason != call.EndEnded || e.LastUserID != 2 || len(e.Remaining) != 1 {
		t.Errorf("CallEnded = %+v", e)
	}
	checkIndexes(t, s)
}

// --- удаление из группы, сводки, копии ---

func TestRemoveUser(t *testing.T) {
	s := NewCallStore()
	if res := s.RemoveUser(groupA, 1, t0); res.Room != nil || len(res.Events) != 0 {
		t.Errorf("no room = %+v", res)
	}
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	if res := s.RemoveUser(groupA, 3, t0); len(res.Events) != 0 {
		t.Errorf("no seat = %+v", res)
	}
	res := s.RemoveUser(groupA, 1, t0)
	wantKinds(t, res.Events, "PeerLeft")
	if res.Events[0].(call.PeerLeft).Reason != call.LeftByUser || len(res.Room.Peers) != 1 {
		t.Errorf("RemoveUser = %+v", res)
	}
	res = s.RemoveUser(groupA, 2, t0)
	wantKinds(t, res.Events, "PeerLeft,CallEnded")
	if res.Room != nil {
		t.Error("room must be closed")
	}
	checkIndexes(t, s)
}

func TestSummariesAndSnapshots(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupB, 2, "c2")

	sums := s.Summaries([]int64{groupA, 999, groupB})
	if len(sums) != 2 || sums[0].ChatID != groupA || sums[1].ChatID != groupB || sums[0].Count() != 1 {
		t.Errorf("Summaries = %+v", sums)
	}
	if len(s.Summaries(nil)) != 0 {
		t.Error("Summaries(nil) must be empty")
	}

	snap, ok := s.Snapshot(callID(1))
	if !ok {
		t.Fatal("Snapshot not found")
	}
	snap.Peers[0].Name = "changed"
	byChat, _ := s.SnapshotByChat(groupA)
	if byChat.Peers[0].Name == "changed" {
		t.Error("Snapshot shares memory with the room")
	}
	if _, ok := s.Snapshot(callID(9)); ok {
		t.Error("unknown call found")
	}
	if _, ok := s.SnapshotByChat(999); ok {
		t.Error("unknown chat found")
	}

	seat, ok := s.Seat("c2")
	if !ok || seat.CallID != callID(2) || seat.ChatID != groupB || seat.Peer.UserID != 2 {
		t.Errorf("Seat = %+v, %v", seat, ok)
	}
}

// Удержанное место после обрыва не мешает войти в другую комнату: прежнее
// освобождается как обычный уход.
func TestJoinOtherRoomFreesHeldSeat(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	s.ConnectionLost("c1", t0)
	res := mustJoin(t, s, groupB, 1, "c1b")
	wantKinds(t, res.Events, "PeerLeft,CallStarted,PeerJoined")
	if left := res.Events[0].(call.PeerLeft); left.CallID != callID(1) || left.Reason != call.LeftByUser {
		t.Errorf("PeerLeft = %+v", left)
	}
	checkIndexes(t, s)
}

// Гость, вернувшийся на удержанное место, не пишет строк left/joined.
func TestGuestReconnectWritesNoChatLines(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	if _, err := joinGuest(s, callID(1), "guest", "g1", t0); err != nil {
		t.Fatal(err)
	}
	s.ConnectionLost("g1", t0)
	res, err := joinGuest(s, callID(1), "guest", "g1b", t0.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,PeerJoined")
	if left := res.Events[0].(call.PeerLeft); left.Reason != call.LeftReplaced || left.Peer.ConnID != "" {
		t.Errorf("PeerLeft = %+v", left)
	}
	if h := s.ChatHistory(callID(1)); len(h) != 1 || h[0].Event != call.ChatJoined {
		t.Errorf("chat = %+v", h)
	}
	if out := s.ExpireLost(t0.Add(time.Hour)); len(out) != 0 {
		t.Errorf("nothing to expire: %+v", out)
	}
	checkIndexes(t, s)
}

// Место пользователя и место соединения в одной чужой комнате: первый уход
// закрывает её, второй ключ пропускается (раньше — nil dereference).
func TestJoinLeavesTwoSeatsOfOneClosingRoom(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c2")
	if _, err := joinGuest(s, callID(1), "guest", "c1", t0); err != nil {
		t.Fatal(err)
	}
	res, err := joinUser(s, groupB, 1, "c1", t0)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,CallEnded,CallStarted,PeerJoined")
	ended := res.Events[1].(call.CallEnded)
	if ended.CallID != callID(1) || len(ended.Remaining) != 1 || ended.Remaining[0].ID != "guest" {
		t.Errorf("CallEnded = %+v", ended)
	}
	if _, ok := s.Snapshot(callID(1)); ok {
		t.Error("room A must be closed")
	}
	checkIndexes(t, s)
}

// Гость на соединении пользователя не вытесняет его как замену: место
// пользователя освобождается уходом, группа без пользователей закрывается, а
// гость не входит.
func TestGuestOnUserConnectionClosesRoom(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	res, err := joinGuest(s, callID(1), "guest", "c1", t0)
	if !errors.Is(err, call.ErrCallNotFound) {
		t.Fatalf("JoinGuest = %v, want ErrCallNotFound", err)
	}
	wantKinds(t, res.Events, "PeerLeft,CallEnded")
	if left := res.Events[0].(call.PeerLeft); left.Reason != call.LeftByUser || left.Peer.UserID != 1 {
		t.Errorf("PeerLeft = %+v", left)
	}
	if e := res.Events[1].(call.CallEnded); e.LastUserID != 1 || len(e.Remaining) != 0 {
		t.Errorf("CallEnded = %+v", e)
	}
	if len(s.rooms) != 0 {
		t.Error("room with guests only must not exist")
	}
	checkIndexes(t, s)

	// Если пользователи остаются, гость входит, а место пользователя — уход.
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	res, err = joinGuest(s, callID(1), "guest", "c1", t0)
	if err != nil {
		t.Fatal(err)
	}
	wantKinds(t, res.Events, "PeerLeft,PeerJoined,ChatMessageAdded")
	if len(res.Room.Peers) != 2 {
		t.Errorf("room = %+v", res.Room.Peers)
	}
	checkIndexes(t, s)
}

// В неотвеченный личный вызов обычным входом не войти.
func TestJoinRingingRoomRefused(t *testing.T) {
	s := NewCallStore()
	seedDirect(s, callID(3), directC, directPeer(1, "c1"))
	s.rooms[callID(3)].State = call.StateRinging
	before, _ := s.Snapshot(callID(3))

	in := call.JoinInput{ChatID: directC, Kind: call.KindDirect, Peer: directPeer(2, "c2"), Now: t0, NewCallID: callID(3)}
	if _, err := s.Join(in); !errors.Is(err, call.ErrCallNotActive) {
		t.Errorf("Join ringing = %v, want ErrCallNotActive", err)
	}
	in.Peer = directPeer(1, "c1b")
	if _, err := s.Join(in); !errors.Is(err, call.ErrCallNotActive) {
		t.Errorf("caller rejoin ringing = %v, want ErrCallNotActive", err)
	}
	after, _ := s.Snapshot(callID(3))
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Errorf("refused Join changed the room: %+v", after)
	}
	if seat, ok := s.Seat("c1"); !ok || seat.Peer.ID != "c1-p" {
		t.Error("caller lost the seat")
	}

	// Групповая комната не в active (не бывает сейчас, но проверка общая).
	mustJoin(t, s, groupA, 5, "c5")
	s.rooms[callID(1)].State = call.StateRinging
	if _, err := joinGuest(s, callID(1), "guest", "g1", t0); !errors.Is(err, call.ErrCallNotActive) {
		t.Errorf("JoinGuest not active = %v, want ErrCallNotActive", err)
	}
	if _, err := joinUser(s, groupA, 6, "c6", t0); !errors.Is(err, call.ErrCallNotActive) {
		t.Errorf("Join group not active = %v, want ErrCallNotActive", err)
	}
	checkIndexes(t, s)
}

// --- остановка ---

func TestCloseAll(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "a1")
	mustJoin(t, s, groupA, 2, "a2")
	if _, err := joinGuest(s, callID(1), "guest-1", "g1", t0); err != nil {
		t.Fatal(err)
	}
	mustJoin(t, s, groupB, 3, "b1")

	results := s.CloseAll(call.EndEnded, t0.Add(90*time.Second))
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	byChat := map[int64]call.CallEnded{}
	for _, r := range results {
		if r.Room != nil {
			t.Errorf("closed room snapshot = %+v", r.Room)
		}
		wantKinds(t, r.Events, "CallEnded")
		ev := r.Events[0].(call.CallEnded)
		byChat[ev.ChatID] = ev
	}
	a := byChat[groupA]
	if a.Reason != call.EndEnded || a.LastUserID != 1 || len(a.Remaining) != 3 || a.Duration != 90*time.Second {
		t.Errorf("group A ended = %+v", a)
	}
	if b := byChat[groupB]; b.LastUserID != 3 || len(b.Remaining) != 1 {
		t.Errorf("group B ended = %+v", b)
	}
	checkIndexes(t, s)
	if len(s.rooms) != 0 {
		t.Errorf("rooms left: %d", len(s.rooms))
	}
	if again := s.CloseAll(call.EndEnded, t0); len(again) != 0 {
		t.Errorf("second CloseAll = %+v", again)
	}
}
