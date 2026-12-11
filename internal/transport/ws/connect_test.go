package ws

import (
	"context"
	"sync"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// OnConnect вызывается для соединения пользователя после регистрации; кадр,
// поставленный хуком в очередь соединения, уходит после ready. Гостю хук не
// вызывается, а OnDisconnect парный.
func TestHub_OnConnect(t *testing.T) {
	ctx := testCtx(t)
	guests := NewMockGuestAuthenticator(gomock.NewController(t))
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "g").Return(testGuest("g1"), nil)
	env := startHub(t, HubConfig{}, Deps{Guests: guests})

	var (
		mu        sync.Mutex
		connected []Client
	)
	gone := make(chan Client, 4)
	env.hub.OnConnect(func(ctx context.Context, c Client) {
		if env.hub.lookup(c.ConnID) == nil {
			t.Error("OnConnect: connection is not registered yet")
		}
		mu.Lock()
		connected = append(connected, c)
		mu.Unlock()
		env.hub.ToConn(ctx, c.ConnID, testEvent{chatID: 7})
	})
	env.hub.OnDisconnect(func(_ context.Context, c Client) { gone <- c })

	c := env.connectUser(ctx, t, "tok", 1, 10)
	var p dto.ChatRemovedPayload
	expect(ctx, t, c, dto.TypeChatRemoved, &p)
	if p.ChatID != 7 {
		t.Fatalf("event chat_id %d, want 7", p.ChatID)
	}

	g := dial(ctx, t, env.url+"/ws/guest", "")
	send(ctx, t, g, `{"type":"guest.auth","payload":{"guest_token":"g"}}`)
	expect(ctx, t, g, dto.TypeReady, nil)
	send(ctx, t, g, `{"type":"ping","payload":{}}`)
	expect(ctx, t, g, dto.TypePong, nil) // кадра от хука перед pong нет

	mu.Lock()
	if len(connected) != 1 || connected[0].UserID != 1 || connected[0].Guest != nil {
		t.Errorf("OnConnect clients %+v, want only user 1", connected)
	}
	id := connected[0].ConnID
	mu.Unlock()

	_ = c.CloseNow()
	select {
	case got := <-gone:
		if got.ConnID != id {
			t.Errorf("OnDisconnect %+v, want conn %s", got, id)
		}
	case <-ctx.Done():
		t.Fatal("OnDisconnect was not called")
	}
}

func TestHub_OnConnectAfterStartPanics(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{}, Deps{})
	env.connectUser(ctx, t, "tok", 1, 10)
	defer func() {
		if recover() == nil {
			t.Error("OnConnect after start must panic")
		}
	}()
	env.hub.OnConnect(func(context.Context, Client) {})
}
