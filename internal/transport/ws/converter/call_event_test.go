package converter_test

import (
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// encodeWith — как encodeAny, но с адресом сервиса (гостевая ссылка).
func encodeWith(t *testing.T, ev converter.Events, e call.StateView) dto.CallState {
	t.Helper()
	typ, payload, err := ev.Event(e)
	if err != nil || typ != dto.TypeCallState {
		t.Fatalf("Event(StateView) = %s, %v", typ, err)
	}
	frame, err := dto.Encode(typ, payload)
	if err != nil {
		t.Fatal(err)
	}
	schematest.ValidateJSON(t, "ws/protocol.yaml#/definitions/ServerCallState", frame)
	var st dto.CallState
	payloadOf(t, frame, &st)
	return st
}

func TestEventCallState(t *testing.T) {
	snap := room().Snapshot()
	snap.ScreenPeerID = snap.Peers[0].ID
	chatLog := []call.ChatMessage{{ID: 1, PeerID: snap.Peers[1].ID, Name: "Катя", IsGuest: true, Kind: call.ChatSystem, Event: call.ChatJoined, SentAt: t0}}
	view := call.StateView{Room: snap, Self: snap.Peers[0].ID, Chat: chatLog}

	st := encodeWith(t, converter.Events{PublicURL: "https://stream.example/"}, view)
	if st.SelfPeerID != string(snap.Peers[0].ID) || len(st.Peers) != 2 || len(st.Chat) != 1 ||
		st.ScreenPeerID == nil || st.GuestLink == nil || st.GuestLink.Url != "https://stream.example/g/Z3Vlc3RMaW5rVG9rZW4x" {
		t.Errorf("call.state = %+v", st)
	}
	view.ForGuest = true
	view.Self = snap.Peers[1].ID
	if st := encodeWith(t, converter.Events{PublicURL: "https://stream.example"}, view); st.GuestLink != nil {
		t.Errorf("guest sees the guest link: %+v", st.GuestLink)
	}
	// Личный звонок: чата нет — пустой список, не null.
	snap.Kind, snap.Title, snap.GuestLink = call.KindDirect, "", nil
	encodeAny(t, call.StateView{Room: snap, Self: snap.Peers[0].ID}, "ServerCallState")
}

func TestEventCallPeersScreenChat(t *testing.T) {
	r := room()
	p := r.Peers[0]
	p.Reconnecting = true
	encodeAny(t, call.PeerJoined{CallID: callID, ChatID: 10, Peer: r.Peers[1]}, "ServerCallPeerJoined")
	frame := encodeAny(t, call.PeerUpdated{CallID: callID, Peer: p}, "ServerCallPeerUpdated")
	var upd dto.CallPeerPayload
	payloadOf(t, frame, &upd)
	if !upd.Peer.Reconnecting || upd.Peer.UserId == nil || *upd.Peer.UserId != 1 {
		t.Errorf("call.peer.updated = %+v", upd)
	}
	for _, reason := range []call.LeftReason{call.LeftByUser, call.LeftLost, call.LeftReplaced} {
		encodeAny(t, call.PeerLeft{CallID: callID, ChatID: 10, Peer: p, Reason: reason}, "ServerCallPeerLeft")
	}
	encodeAny(t, call.ScreenChanged{CallID: callID, PeerID: p.ID}, "ServerCallScreen")
	encodeAny(t, call.ScreenChanged{CallID: callID}, "ServerCallScreen")
	encodeAny(t, call.ChatMessageAdded{CallID: callID, Message: call.ChatMessage{
		ID: 3, PeerID: p.ID, Name: "Анна", Kind: call.ChatText, Text: "привет", SentAt: t0,
	}}, "ServerCallChat")
}

func TestEventCallSummaryAndEnded(t *testing.T) {
	s := room().Summary()
	encodeAny(t, call.SummaryChanged{ChatID: 10, Summary: &s}, "ServerCallSummary")
	frame := encodeAny(t, call.SummaryChanged{ChatID: 10}, "ServerCallSummary")
	var sum dto.CallSummaryPayload
	payloadOf(t, frame, &sum)
	if sum.ChatID != 10 || sum.Call != nil {
		t.Errorf("call.summary null = %+v", sum)
	}

	cases := []struct {
		reason call.EndReason
		want   *int
	}{
		{call.EndEnded, ptr(75)},
		{call.EndHangup, ptr(75)},
		{call.EndCancelled, nil},
		{call.EndNoAnswer, nil},
	}
	for _, tc := range cases {
		frame := encodeAny(t, call.CallEnded{CallID: callID, ChatID: 10, Reason: tc.reason, Duration: 75*time.Second + 300*time.Millisecond}, "ServerCallEnded")
		var p dto.CallEndedPayload
		payloadOf(t, frame, &p)
		if (p.DurationSec == nil) != (tc.want == nil) || (p.DurationSec != nil && *p.DurationSec != *tc.want) || p.Reason != dto.CallEndReason(tc.reason) {
			t.Errorf("%s: call.ended = %+v", tc.reason, p)
		}
	}
}

// Неотвеченный вызов, закрытый с ended (остановка сервера), — без
// длительности; причины «на другой вкладке» — по схеме.
func TestEventCallEndedMissed(t *testing.T) {
	for _, ev := range []call.CallEnded{
		{CallID: callID, ChatID: 20, Kind: call.KindDirect, Reason: call.EndEnded, Missed: true},
		{CallID: callID, ChatID: 20, Kind: call.KindDirect, Reason: call.EndAnsweredElsewhere},
		{CallID: callID, ChatID: 20, Kind: call.KindDirect, Reason: call.EndDeclinedElsewhere, Missed: true},
		{CallID: callID, ChatID: 20, Kind: call.KindDirect, Reason: call.EndBusy, Missed: true},
	} {
		var p dto.CallEndedPayload
		payloadOf(t, encodeAny(t, ev, "ServerCallEnded"), &p)
		if p.DurationSec != nil || p.Reason != dto.CallEndReason(ev.Reason) {
			t.Errorf("%s: call.ended = %+v", ev.Reason, p)
		}
	}
}

func TestEventCallRing(t *testing.T) {
	expires := t0.Add(call.RingTimeout)
	frame := encodeAny(t, call.RingStarted{
		CallID: callID, ChatID: 20, CallerID: 1, CalleeID: 2,
		From: user.User{ID: 1, Login: "anna", Name: "Анна"}, ExpiresAt: expires,
	}, "ServerCallRing")
	var p dto.CallRingPayload
	payloadOf(t, frame, &p)
	if p.CallID != dto.UUID(callID) || p.ChatID != 20 || p.From.Id != 1 || !p.ExpiresAt.Equal(expires) {
		t.Errorf("call.ring = %+v", p)
	}
}

func TestEventCallSignal(t *testing.T) {
	frame := encodeAny(t, call.Signal{
		CallID: callID, From: "QW5uYVNtaXJub3ZhMDE", Kind: call.SignalDescription,
		Data: []byte(`{"type":"offer","sdp":"v=0\r\n"}`),
	}, "ServerCallSignal")
	var p dto.CallSignalPayload
	payloadOf(t, frame, &p)
	if p.FromPeerID != "QW5uYVNtaXJub3ZhMDE" || p.Kind != dto.SignalDescription || string(p.Data) != `{"type":"offer","sdp":"v=0\r\n"}` {
		t.Errorf("call.signal = %+v (%s)", p, p.Data)
	}
	for _, data := range [][]byte{nil, []byte("null")} {
		frame := encodeAny(t, call.Signal{CallID: callID, From: "QW5uYVNtaXJub3ZhMDE", Kind: call.SignalCandidate, Data: data}, "ServerCallSignal")
		payloadOf(t, frame, &p)
		if string(p.Data) != "null" {
			t.Errorf("candidate data = %s, want null", p.Data)
		}
	}
}

func ptr(n int) *int { return &n }
