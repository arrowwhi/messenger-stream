package ws

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

func testGuest(peer call.PeerID) GuestPrincipal {
	now := time.Now()
	p := call.Peer{ID: peer, IsGuest: true, Name: "Гость", MicAvailable: true, JoinedAt: now}
	return GuestPrincipal{
		Peer: p,
		Call: call.Summary{
			CallID:       call.ID{1},
			ChatID:       5,
			Kind:         call.KindGroup,
			Participants: []call.Participant{{PeerID: peer, Name: "Гость", IsGuest: true}},
			StartedAt:    now,
		},
	}
}

func TestGuest_AuthTimeout4408(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{AuthTimeout: 200 * time.Millisecond}, Deps{})
	c := dial(ctx, t, env.url+"/ws/guest", "")
	expectClose(ctx, t, c, dto.CloseAuthTimeout)
}

func TestGuest_Rejected4401(t *testing.T) {
	ctx := testCtx(t)
	guests := NewMockGuestAuthenticator(gomock.NewController(t))
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "bad").Return(GuestPrincipal{}, user.ErrUnauthorized)
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "broken").Return(GuestPrincipal{}, errors.New("boom"))
	env := startHub(t, HubConfig{}, Deps{Guests: guests})

	for _, first := range []string{
		`{"type":"ping","payload":{}}`,
		`{"type":"guest.auth","payload":{"guest_token":""}}`,
		`{"type":"guest.auth","payload":{"guest_token":"x","extra":1}}`,
		`not json`,
		`{"type":"guest.auth","payload":{"guest_token":"bad"}}`,
		`{"type":"guest.auth","payload":{"guest_token":"broken"}}`,
	} {
		c := dial(ctx, t, env.url+"/ws/guest", "")
		send(ctx, t, c, first)
		expectClose(ctx, t, c, dto.CloseUnauthorized)
	}
}

func TestGuest_DefaultStubRejects(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	c := dial(ctx, t, env.url+"/ws/guest", "")
	send(ctx, t, c, `{"type":"guest.auth","payload":{"guest_token":"any"}}`)
	expectClose(ctx, t, c, dto.CloseUnauthorized)
}

func TestGuest_ReadyCommandsAndReplace(t *testing.T) {
	ctx := testCtx(t)
	guests := NewMockGuestAuthenticator(gomock.NewController(t))
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "tok").Return(testGuest("g1"), nil).Times(2)
	env := startHub(t, HubConfig{}, Deps{Guests: guests})

	first := dial(ctx, t, env.url+"/ws/guest", "")
	send(ctx, t, first, `{"type":"guest.auth","id":"auth-1","payload":{"guest_token":"tok"}}`)
	var ready dto.ReadyPayload
	expect(ctx, t, first, dto.TypeReady, &ready)
	if ready.UserID != nil || ready.Peer == nil || ready.Peer.PeerId != "g1" || len(ready.Calls) != 1 {
		t.Fatalf("guest ready %+v", ready)
	}
	expectAck(ctx, t, first, "auth-1")

	// Гостю можно ping, нельзя typing и повторный guest.auth не нужен.
	send(ctx, t, first, `{"type":"ping","payload":{}}`)
	expect(ctx, t, first, dto.TypePong, nil)
	send(ctx, t, first, `{"type":"typing","id":"t","payload":{"chat_id":5}}`)
	expectError(ctx, t, first, "t", dto.ErrForbidden)

	// Второе соединение того же гостя вытесняет первое.
	second := dial(ctx, t, env.url+"/ws/guest", "")
	send(ctx, t, second, `{"type":"guest.auth","payload":{"guest_token":"tok"}}`)
	expect(ctx, t, second, dto.TypeReady, nil)
	expectClose(ctx, t, first, dto.CloseReplaced)

	send(ctx, t, second, `{"type":"ping","payload":{}}`)
	expect(ctx, t, second, dto.TypePong, nil)

	// Вытесненный не снимает регистрацию нового.
	waitFor(ctx, t, "one guest connection", func() bool { return env.hub.connCount() == 1 })
	env.hub.mu.RLock()
	got := env.hub.byPeer["g1"]
	env.hub.mu.RUnlock()
	if got == nil {
		t.Fatal("replacing connection is not registered")
	}
}

// События, опубликованные между регистрацией и ready, приходят после ready.
func TestHub_ReadyGoesFirst(t *testing.T) {
	ctx := testCtx(t)
	ready := NewMockReadyProvider(gomock.NewController(t))
	var env *testEnv
	ready.EXPECT().UserReady(gomock.Any(), int64(1)).DoAndReturn(
		func(ctx context.Context, userID int64) ([]call.Summary, []dto.CallRingPayload, error) {
			env.hub.ToUser(ctx, userID, testEvent{chatID: 42})
			return nil, nil, nil
		})
	env = startHub(t, HubConfig{}, Deps{Ready: ready})

	c := env.connectUser(ctx, t, "tok", 1, 10)
	var p dto.ChatRemovedPayload
	expect(ctx, t, c, dto.TypeChatRemoved, &p)
	if p.ChatID != 42 {
		t.Errorf("event chat_id %d, want 42", p.ChatID)
	}
}

func TestHub_ReadyErrorCloses1011(t *testing.T) {
	ctx := testCtx(t)
	ready := NewMockReadyProvider(gomock.NewController(t))
	ready.EXPECT().UserReady(gomock.Any(), int64(1)).Return(nil, nil, errors.New("boom"))
	env := startHub(t, HubConfig{}, Deps{Ready: ready})
	env.auth.add("tok", 1, 10)

	c := dial(ctx, t, env.url+"/ws", "tok")
	expectClose(ctx, t, c, 1011)
}
