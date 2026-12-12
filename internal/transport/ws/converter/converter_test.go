package converter_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

var (
	t0     = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	callID = call.ID{0x7b, 0x6f, 0x1e, 0x2a, 0x1c, 0x55, 0x4d, 0x0e, 0x8a, 0x7a, 0x0f, 0x2b, 0x8f, 0x6b, 0x2c, 0x10}
)

func room() *call.Room {
	r := &call.Room{
		ID: callID, ChatID: 10, Kind: call.KindGroup, State: call.StateActive,
		Title: "Поход на выходных", StartedAt: t0, ActiveSince: t0,
		Peers: []call.Peer{
			{ID: "QW5uYVNtaXJub3ZhMDE", UserID: 1, Name: "Анна", MicAvailable: true, JoinedAt: t0},
			{ID: "S2F0eWFHdWVzdDAwMDE", IsGuest: true, Name: "Катя", MicAvailable: true, JoinedAt: t0},
		},
		GuestLink: &call.GuestLink{Token: "Z3Vlc3RMaW5rVG9rZW4x", CallID: callID},
	}
	return r
}

func TestCallStateHidesGuestLinkFromGuests(t *testing.T) {
	r := room()
	forUser := converter.CallState(r, "QW5uYVNtaXJub3ZhMDE", false, "https://stream.local")
	if forUser.GuestLink == nil || forUser.GuestLink.Url != "https://stream.local/g/Z3Vlc3RMaW5rVG9rZW4x" {
		t.Errorf("user must see the guest link: %+v", forUser.GuestLink)
	}
	forGuest := converter.CallState(r, "S2F0eWFHdWVzdDAwMDE", true, "https://stream.local")
	if forGuest.GuestLink != nil {
		t.Error("guest must not see the guest link")
	}
	if forGuest.SelfPeerID != "S2F0eWFHdWVzdDAwMDE" || forGuest.Capacity != 5 || len(forGuest.Peers) != 2 {
		t.Errorf("call state = %+v", forGuest)
	}
	if forGuest.Title == nil || *forGuest.Title != "Поход на выходных" {
		t.Errorf("title = %v", forGuest.Title)
	}
	if forGuest.ScreenPeerID != nil || forGuest.Chat == nil {
		t.Errorf("no screen and empty (non-nil) chat expected: %+v", forGuest)
	}
}

func TestCallStateRingingDirect(t *testing.T) {
	r := &call.Room{ID: callID, ChatID: 11, Kind: call.KindDirect, State: call.StateRinging, StartedAt: t0, ScreenPeerID: "x"}
	s := converter.CallState(r, "x", false, "")
	if s.State != dto.CallStateRinging || s.Title != nil || s.GuestLink != nil {
		t.Errorf("direct ringing state = %+v", s)
	}
	if s.ScreenPeerID == nil || *s.ScreenPeerID != "x" {
		t.Errorf("screen peer = %v", s.ScreenPeerID)
	}
}

func TestCallChatMessage(t *testing.T) {
	text := converter.CallChatMessage(call.ChatMessage{ID: 3, PeerID: "p", Name: "Катя", IsGuest: true, Kind: call.ChatText, Text: "Привет", SentAt: t0})
	if text.Kind != "text" || text.Text == nil || *text.Text != "Привет" || text.Event != nil {
		t.Errorf("text message = %+v", text)
	}
	sys := converter.CallChatMessage(call.ChatMessage{ID: 4, PeerID: "p", Name: "Катя", IsGuest: true, Kind: call.ChatSystem, Event: call.ChatLeft, SentAt: t0})
	if sys.Kind != "system" || sys.Event == nil || *sys.Event != "left" || sys.Text != nil {
		t.Errorf("system message = %+v", sys)
	}
	if got := converter.CallChatMessages(nil); got == nil {
		t.Error("CallChatMessages(nil) must be an empty slice")
	}
}

func TestCallRingAndEnded(t *testing.T) {
	r := &call.Room{ID: callID, ChatID: 11, Kind: call.KindDirect, State: call.StateRinging, StartedAt: t0}
	ring := converter.CallRing(r, user.User{ID: 1, Login: "anna", Name: "Анна"})
	if !ring.ExpiresAt.Equal(t0.Add(45*time.Second)) || ring.From.Id != 1 || ring.ChatID != 11 {
		t.Errorf("ring = %+v", ring)
	}

	notAnswered := converter.CallEnded(r, call.EndNoAnswer, t0.Add(45*time.Second))
	if notAnswered.DurationSec != nil || notAnswered.Reason != dto.EndNoAnswer {
		t.Errorf("unanswered call must have no duration: %+v", notAnswered)
	}
	raw, _ := json.Marshal(notAnswered)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if _, ok := m["duration_sec"]; ok {
		t.Error("duration_sec must be omitted when the call was not active")
	}

	r.State, r.ActiveSince = call.StateActive, t0.Add(10*time.Second)
	hangup := converter.CallEnded(r, call.EndHangup, t0.Add(10*time.Second+12*time.Minute))
	if hangup.DurationSec == nil || *hangup.DurationSec != 720 {
		t.Errorf("duration = %v, want 720", hangup.DurationSec)
	}
}

func TestReadyAndSmallPayloads(t *testing.T) {
	r := room()
	u := converter.ReadyForUser(1, t0, nil, nil)
	if u.UserID == nil || *u.UserID != 1 || u.Peer != nil || u.Calls == nil || u.Ringing == nil {
		t.Errorf("user ready = %+v", u)
	}
	g := converter.ReadyForGuest(r.Peers[1], t0, r.Summary())
	if g.UserID != nil || g.Peer == nil || !g.Peer.IsGuest || len(g.Calls) != 1 || g.Ringing == nil {
		t.Errorf("guest ready = %+v", g)
	}

	if s := converter.CallSummary(10, nil); s.Call != nil || s.ChatID != 10 {
		t.Errorf("ended summary = %+v", s)
	}
	if s := converter.CallScreen(callID, ""); s.PeerID != nil {
		t.Error("stopped screen must have null peer_id")
	}
	if l := converter.CallPeerLeft(callID, "p", call.LeftReplaced); l.Reason != dto.LeftReplaced || l.PeerID != "p" {
		t.Errorf("peer left = %+v", l)
	}
}

func TestErrorCode(t *testing.T) {
	cases := map[error]dto.ErrorCode{
		call.ErrRoomFull:       dto.ErrRoomFull,
		call.ErrScreenBusy:     dto.ErrScreenBusy,
		call.ErrGuestScreen:    dto.ErrForbidden,
		call.ErrNotInCall:      dto.ErrNotInCall,
		chat.ErrNotMember:      dto.ErrForbidden,
		chat.ErrChatNotFound:   dto.ErrNotFound,
		user.ErrUnauthorized:   dto.ErrUnauthorized,
		call.ErrCallNotFound:   dto.ErrNotFound,
		call.ErrPeerNotFound:   dto.ErrNotFound,
		call.ErrChatForbidden:  dto.ErrForbidden,
		call.ErrCallNotActive:  dto.ErrBusy,
		call.ErrUnavailable:    dto.ErrCallEnded,
		call.ErrPeerOverloaded: dto.ErrRateLimited,
		fmt.Errorf("decode: %w", converter.ErrBadRequest): dto.ErrBadRequest,
		errors.New("db is down"):                          dto.ErrInternal,
	}
	for err, want := range cases {
		if got := converter.ErrorCode(err); got != want {
			t.Errorf("ErrorCode(%v) = %q, want %q", err, got, want)
		}
		if converter.ErrorMessage(want) == "" {
			t.Errorf("ErrorMessage(%q) is empty", want)
		}
	}
}

// unknownEvent — событие без ветки в converter.Event.
type unknownEvent struct{}

func (unknownEvent) RealtimeEvent() {}

func TestEventUnknown(t *testing.T) {
	for _, e := range []realtime.Event{nil, unknownEvent{}} {
		if _, _, err := converter.Event(e); !errors.Is(err, converter.ErrUnknownEvent) {
			t.Errorf("Event(%T) error = %v, want ErrUnknownEvent", e, err)
		}
	}
}
