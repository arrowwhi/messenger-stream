package converter_test

import (
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

func TestEventGuestLink(t *testing.T) {
	id := call.ID{0x7b, 0x6f, 0x1e, 0x2a, 0x1c, 0x55, 0x4d, 0x0e, 0x8a, 0x7a, 0x0f, 0x2b, 0x8f, 0x6b, 0x2c, 0x10}
	link := &call.GuestLink{Token: "Z3Vlc3RMaW5rVG9rZW4x", CallID: id, CreatedBy: 1, CreatedAt: t0}

	frame := encodeAny(t, call.GuestLinkChanged{CallID: id, Link: link, BaseURL: "https://stream.local/"}, "ServerCallGuestLink")
	var got dto.CallGuestLinkPayload
	payloadOf(t, frame, &got)
	if got.Link == nil || got.Link.Token != link.Token || got.Link.Url != "https://stream.local/g/"+link.Token {
		t.Errorf("created link payload = %+v", got)
	}
	if got.CallID.String() != id.String() {
		t.Errorf("call_id = %s, want %s", got.CallID, id)
	}

	frame = encodeAny(t, call.GuestLinkChanged{CallID: id}, "ServerCallGuestLink")
	got = dto.CallGuestLinkPayload{}
	payloadOf(t, frame, &got)
	if got.Link != nil {
		t.Errorf("revoked link payload = %+v, want link null", got)
	}
}
