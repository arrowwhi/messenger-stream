package ws

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

func TestTokenBucket(t *testing.T) {
	b := newTokenBucket(2, 3) // 2 в секунду, всплеск 3
	now := time.Unix(0, 0)
	for i := range 3 {
		if !b.allow(now) {
			t.Fatalf("burst frame %d denied", i)
		}
	}
	if b.allow(now) {
		t.Fatal("frame over burst allowed")
	}
	now = now.Add(500 * time.Millisecond) // +1 токен
	if !b.allow(now) || b.allow(now) {
		t.Fatal("after 0.5 s exactly one frame must pass")
	}
	now = now.Add(time.Hour) // копится не больше всплеска
	for range 3 {
		if !b.allow(now) {
			t.Fatal("refilled burst denied")
		}
	}
	if b.allow(now) {
		t.Fatal("bucket refilled over burst")
	}
}

func TestStrikeWindow(t *testing.T) {
	s := newStrikeWindow(3, 10*time.Second)
	now := time.Unix(0, 0)
	if s.add(now) || s.add(now.Add(time.Second)) {
		t.Fatal("fewer than limit strikes must not trip")
	}
	// Третий отказ через 20 с: самый старый вне окна.
	if s.add(now.Add(20 * time.Second)) {
		t.Fatal("strikes spread over more than the window tripped")
	}
	// Последние три: 1 с, 20 с, 21 с — тоже шире окна.
	if s.add(now.Add(21 * time.Second)) {
		t.Fatal("strikes 1s..21s tripped")
	}
	// 20 с, 21 с, 22 с — в окне.
	if !s.add(now.Add(22 * time.Second)) {
		t.Fatal("three strikes within the window did not trip")
	}
}

func TestParseFrame(t *testing.T) {
	ok := []string{
		`{"type":"ping","payload":{}}`,
		`{"type":"typing","id":"x","payload":{"chat_id":1}}`,
		`{"type":"ping","id":"` + strings.Repeat("я", 64) + `","payload":{}}`,
		` {"payload": {} ,"type":"ping"} `,
	}
	for _, raw := range ok {
		if _, _, err := parseFrame([]byte(raw)); err != nil {
			t.Errorf("parseFrame(%s): %v", raw, err)
		}
	}
	bad := []string{
		``, `null`, `[]`, `{"type":"ping"}`, `{"type":"ping","payload":[]}`,
		`{"type":"ping","payload":"x"}`, `{"payload":{}}`, `{"type":"ping","payload":{},"x":1}`,
		`{"type":"ping","payload":{}} {}`, `{"type":"ping","id":1,"payload":{}}`,
		`{"type":"ping","id":"` + strings.Repeat("я", 65) + `","payload":{}}`,
	}
	for _, raw := range bad {
		if _, _, err := parseFrame([]byte(raw)); err == nil {
			t.Errorf("parseFrame(%s): want error", raw)
		}
	}
}

func TestDecodePayload(t *testing.T) {
	p, err := DecodePayload[dto.ChatIDPayload](json.RawMessage(`{"chat_id":5}`))
	if err != nil || p.ChatID != 5 {
		t.Fatalf("DecodePayload = %+v, %v", p, err)
	}
	for _, raw := range []string{`{"chat_id":5,"x":1}`, `{"chat_id":"5"}`, `{"chat_id":5}{}`, `nope`} {
		_, err := DecodePayload[dto.ChatIDPayload](json.RawMessage(raw))
		if !errors.Is(err, converter.ErrBadRequest) {
			t.Errorf("DecodePayload(%s) = %v, want ErrBadRequest", raw, err)
		}
		if converter.ErrorCode(err) != dto.ErrBadRequest {
			t.Errorf("ErrorCode(%v) is not bad_request", err)
		}
	}
}
