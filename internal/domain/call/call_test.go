package call_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

func newRoom(peers ...call.Peer) *call.Room {
	return &call.Room{ChatID: 10, Kind: call.KindGroup, State: call.StateActive, Peers: peers}
}

func user(id string, userID int64) call.Peer {
	return call.Peer{ID: call.PeerID(id), UserID: userID, Name: "user " + id}
}

func guest(id string) call.Peer {
	return call.Peer{ID: call.PeerID(id), IsGuest: true, Name: "guest " + id}
}

func TestRoomCapacity(t *testing.T) {
	r := newRoom()
	for i := range call.Capacity {
		if err := r.Add(user(fmt.Sprintf("p%d", i), int64(i+1))); err != nil {
			t.Fatalf("Add #%d: %v", i+1, err)
		}
	}
	if !r.Full() || r.Count() != call.Capacity {
		t.Fatalf("room with %d peers must be full", r.Count())
	}
	if err := r.Add(guest("g6")); !errors.Is(err, call.ErrRoomFull) {
		t.Errorf("sixth Add = %v, want ErrRoomFull", err)
	}
}

func TestRoomScreen(t *testing.T) {
	r := newRoom(user("a", 1), user("b", 2), guest("g"))

	if err := r.StartScreen("a"); err != nil {
		t.Fatalf("StartScreen(a): %v", err)
	}
	if err := r.StartScreen("a"); err != nil {
		t.Errorf("repeated StartScreen by the same peer: %v", err)
	}
	if err := r.StartScreen("b"); !errors.Is(err, call.ErrScreenBusy) {
		t.Errorf("StartScreen(b) while a shares = %v, want ErrScreenBusy", err)
	}
	if err := r.StartScreen("g"); !errors.Is(err, call.ErrGuestScreen) {
		t.Errorf("StartScreen(guest) = %v, want ErrGuestScreen", err)
	}
	if err := r.StartScreen("zz"); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("StartScreen(stranger) = %v, want ErrNotInCall", err)
	}
	if r.StopScreen("b") {
		t.Error("StopScreen by non-sharing peer must do nothing")
	}

	// Уход показывающего снимает показ.
	removed, stopped := r.Remove("a")
	if !removed || !stopped || r.ScreenPeerID != "" {
		t.Errorf("Remove(sharing) = %v, %v; screen=%q", removed, stopped, r.ScreenPeerID)
	}
	if err := r.StartScreen("b"); err != nil {
		t.Errorf("StartScreen(b) after a left: %v", err)
	}
	if !r.StopScreen("b") || r.ScreenPeerID != "" {
		t.Error("StopScreen(b) must clear the screen")
	}
	if removed, _ := r.Remove("nobody"); removed {
		t.Error("Remove of unknown peer must report false")
	}
}

func TestRoomUsersAndGuests(t *testing.T) {
	r := newRoom(user("a", 1), guest("g"))
	if !r.HasUsers() || !r.HasGuests() {
		t.Fatal("room has a user and a guest")
	}
	if p, ok := r.PeerByUser(1); !ok || p.ID != "a" {
		t.Errorf("PeerByUser(1) = %v, %v", p, ok)
	}
	if _, ok := r.PeerByUser(2); ok {
		t.Error("PeerByUser(2) must not be found")
	}
	r.Remove("a")
	if r.HasUsers() {
		t.Error("only a guest is left — HasUsers must be false")
	}
}

func TestRoomSummaryAndDuration(t *testing.T) {
	start := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	r := newRoom(user("a", 1), guest("g"))
	r.StartedAt = start
	r.ActiveSince = start

	s := r.Summary()
	if s.Count() != 2 || s.ChatID != 10 || s.Kind != call.KindGroup || !s.StartedAt.Equal(start) {
		t.Errorf("Summary = %+v", s)
	}
	if !s.Participants[1].IsGuest || s.Participants[1].UserID != 0 {
		t.Errorf("guest participant = %+v", s.Participants[1])
	}

	if got := r.Duration(start.Add(12 * time.Minute)); got != 12*time.Minute {
		t.Errorf("Duration = %v, want 12m", got)
	}
	r.State = call.StateRinging
	if got := r.Duration(start.Add(time.Minute)); got != 0 {
		t.Errorf("ringing Duration = %v, want 0", got)
	}
}

// У группы ActiveSince может быть не задан: длительность считается от StartedAt.
func TestGroupDurationWithoutActiveSince(t *testing.T) {
	start := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	r := &call.Room{Kind: call.KindGroup, State: call.StateActive, StartedAt: start}
	if got := r.Duration(start.Add(34 * time.Minute)); got != 34*time.Minute {
		t.Errorf("Duration = %v, want 34m", got)
	}
	if got := r.Duration(start.Add(-time.Second)); got != 0 {
		t.Errorf("Duration before start = %v, want 0", got)
	}
	if got := (&call.Room{State: call.StateActive}).Duration(start); got != 0 {
		t.Errorf("Duration without any start = %v, want 0", got)
	}
}

func TestConversationStart(t *testing.T) {
	invited := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	answered := invited.Add(10 * time.Second)
	r := &call.Room{Kind: call.KindDirect, State: call.StateRinging, StartedAt: invited}
	if got := r.ConversationStart(); !got.Equal(invited) {
		t.Errorf("ringing ConversationStart = %v, want invite time", got)
	}
	r.State, r.ActiveSince = call.StateActive, answered
	if got := r.ConversationStart(); !got.Equal(answered) {
		t.Errorf("active ConversationStart = %v, want answer time", got)
	}
	if got := r.Summary().StartedAt; !got.Equal(answered) {
		t.Errorf("Summary.StartedAt = %v, want answer time", got)
	}
}

func TestChatLogRingBuffer(t *testing.T) {
	var log call.ChatLog
	if items := log.Items(); len(items) != 0 {
		t.Fatalf("empty log Items = %v", items)
	}
	total := call.ChatHistorySize + 25
	for i := 1; i <= total; i++ {
		got, added := log.Append(call.ChatMessage{Kind: call.ChatText, Text: fmt.Sprint(i)})
		if !added || got.ID != int64(i) {
			t.Fatalf("Append #%d got ID %d", i, got.ID)
		}
	}
	items := log.Items()
	if len(items) != call.ChatHistorySize || log.Len() != call.ChatHistorySize {
		t.Fatalf("log keeps %d messages, want %d", len(items), call.ChatHistorySize)
	}
	if items[0].ID != 26 || items[len(items)-1].ID != int64(total) {
		t.Errorf("log window = %d..%d, want 26..%d", items[0].ID, items[len(items)-1].ID, total)
	}
	for i := 1; i < len(items); i++ {
		if items[i].ID != items[i-1].ID+1 {
			t.Fatalf("log items not in order at %d: %d after %d", i, items[i].ID, items[i-1].ID)
		}
	}
}

func TestChatLogDeduplicatesByPeerAndClientID(t *testing.T) {
	var log call.ChatLog
	id := call.ClientID{0x9a, 0x1d, 1}
	first, added := log.Append(call.ChatMessage{PeerID: "guest", Kind: call.ChatText, Text: "Меня слышно?", ClientID: id})
	if !added || first.ID != 1 {
		t.Fatalf("first Append = %+v, added %v", first, added)
	}

	// Повтор того же места с тем же client_id — прежнее сообщение, без нового номера.
	again, added := log.Append(call.ChatMessage{PeerID: "guest", Kind: call.ChatText, Text: "Меня слышно?", ClientID: id})
	if added || again.ID != first.ID || log.Len() != 1 {
		t.Errorf("retry Append = %+v, added %v, len %d", again, added, log.Len())
	}

	// Тот же client_id от другого места — другое сообщение.
	if other, added := log.Append(call.ChatMessage{PeerID: "anna", Kind: call.ChatText, Text: "Да", ClientID: id}); !added || other.ID != 2 {
		t.Errorf("other peer Append = %+v, added %v", other, added)
	}

	// Системные строки без client_id не схлопываются.
	for range 2 {
		if _, added := log.Append(call.ChatMessage{PeerID: "guest", Kind: call.ChatSystem, Event: call.ChatLeft}); !added {
			t.Error("system lines without client_id must not be deduplicated")
		}
	}
	if log.Len() != 4 {
		t.Errorf("log keeps %d messages, want 4", log.Len())
	}
}

func TestValidateGuestNameAndChatText(t *testing.T) {
	if err := call.ValidateGuestName(call.NormalizeGuestName(" Катя ")); err != nil {
		t.Errorf("valid guest name: %v", err)
	}
	if err := call.ValidateGuestName(strings.Repeat("к", 33)); !errors.Is(err, field.ErrTooLong) {
		t.Errorf("long guest name: %v", err)
	}
	if err := call.ValidateChatText("  "); !errors.Is(err, field.ErrRequired) {
		t.Errorf("blank call chat text: %v", err)
	}
	if err := call.ValidateChatText(strings.Repeat("я", 1001)); !errors.Is(err, field.ErrTooLong) {
		t.Errorf("long call chat text: %v", err)
	}
}

func TestPolite(t *testing.T) {
	if !call.Polite("b", "a") || call.Polite("a", "b") {
		t.Error("the peer with the lexicographically greater id is polite")
	}
}

func TestIDString(t *testing.T) {
	id := call.ID{0x7b, 0x6f, 0x1e, 0x2a, 0x1c, 0x55, 0x4d, 0x0e, 0x8a, 0x7a, 0x0f, 0x2b, 0x8f, 0x6b, 0x2c, 0x10}
	if got, want := id.String(), "7b6f1e2a-1c55-4d0e-8a7a-0f2b8f6b2c10"; got != want {
		t.Errorf("ID.String() = %q, want %q", got, want)
	}
}
