package ws

import (
	"crypto/sha256"
	"sync"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
)

// guest.auth через настоящую проверку токенов (usecase guest.Sessions поверх
// хранилищ в памяти): действующий токен проходит, неизвестный, истёкший и
// токен закрытой комнаты — 4401.
func TestGuest_AuthWithGuestSessions(t *testing.T) {
	ctx := testCtx(t)
	rooms := memory.NewCallStore()
	tokens := memory.NewGuestTokenStore()
	var (
		mu    sync.Mutex
		clock = time.Now()
	)
	sessions, err := guest.NewSessions(guest.SessionsDeps{Rooms: rooms, Tokens: tokens, Now: func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}})
	if err != nil {
		t.Fatal(err)
	}
	env := startHub(t, HubConfig{}, Deps{Guests: GuestAuth(sessions)})

	res, err := rooms.Join(call.JoinInput{
		ChatID: 5, Kind: call.KindGroup, Title: "Друзья", Now: clock, NewCallID: call.ID{5},
		Peer: call.Peer{ID: "user-peer-00000001", ConnID: "u1", UserID: 1, Name: "Анна", MicAvailable: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	issue := func(token string, peer call.PeerID, ttl time.Duration) {
		t.Helper()
		if err := tokens.Issue(call.GuestSession{
			TokenHash: sha256.Sum256([]byte(token)), PeerID: peer, Name: "Катя", CallID: res.Room.ID,
			CreatedAt: clock, ExpiresAt: clock.Add(ttl),
		}); err != nil {
			t.Fatal(err)
		}
	}
	issue("valid-token", "guest-peer-0000001", time.Hour)
	issue("short-token", "guest-peer-0000002", time.Minute)

	// Действующий токен: ready с местом гостя и его звонком.
	ok := dial(ctx, t, env.url+"/ws/guest", "")
	send(ctx, t, ok, `{"type":"guest.auth","id":"a","payload":{"guest_token":"valid-token"}}`)
	var ready dto.ReadyPayload
	expect(ctx, t, ok, dto.TypeReady, &ready)
	if ready.Peer == nil || ready.Peer.PeerId != "guest-peer-0000001" || !ready.Peer.IsGuest || len(ready.Calls) != 1 ||
		ready.Calls[0].CallId.String() != res.Room.ID.String() {
		t.Fatalf("guest ready = %+v", ready)
	}
	expectAck(ctx, t, ok, "a")

	reject := func(token string) {
		t.Helper()
		c := dial(ctx, t, env.url+"/ws/guest", "")
		send(ctx, t, c, `{"type":"guest.auth","payload":{"guest_token":"`+token+`"}}`)
		expectClose(ctx, t, c, dto.CloseUnauthorized)
	}
	reject("unknown-token")

	// Истёкший токен.
	mu.Lock()
	clock = clock.Add(time.Minute)
	mu.Unlock()
	reject("short-token")

	// Комната закрылась — токен её гостя больше не действует.
	if _, err := rooms.Leave("u1", res.Room.ID, clock); err != nil {
		t.Fatal(err)
	}
	reject("valid-token")
	if n := tokens.Len(); n != 0 {
		t.Errorf("tokens left: %d", n)
	}
}
