package ws

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// leavingCalls — как сигнализация при call.leave гостя: ставит кадр ухода
// его соединению и просит хаб закрыть это соединение (внутри команды).
type leavingCalls struct {
	*fakeCalls
	hub *Hub
}

func (l leavingCalls) Leave(ctx context.Context, conn call.ConnID, id call.ID) error {
	l.hub.ToConn(ctx, realtime.ConnID(conn), testEvent{chatID: 77})
	for _, c := range l.hub.guestConns() {
		if c.id == realtime.ConnID(conn) {
			l.hub.CloseGuestPeer(ctx, c.client.Guest.Peer.ID)
		}
	}
	return l.fakeCalls.Leave(ctx, conn, id)
}

// guestConns — зарегистрированные соединения гостей.
func (h *Hub) guestConns() []*conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*conn, 0, len(h.byPeer))
	for _, c := range h.byPeer {
		out = append(out, c)
	}
	return out
}

// connectGuest проходит guest.auth с токеном tok и дочитывает ready.
func (e *testEnv) connectGuest(ctx context.Context, t *testing.T, tok string) *websocket.Conn {
	t.Helper()
	c := dial(ctx, t, e.url+"/ws/guest", "")
	send(ctx, t, c, `{"type":"guest.auth","payload":{"guest_token":"`+tok+`"}}`)
	expect(ctx, t, c, dto.TypeReady, nil)
	return c
}

// call.leave гостя: кадр ухода, затем ack, затем закрытие 4401; команды,
// пришедшие после leave, уже не выполняются.
func TestGuest_LeaveClosesAfterAck(t *testing.T) {
	ctx := testCtx(t)
	guests := NewMockGuestAuthenticator(gomock.NewController(t))
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "tok").Return(testGuest("g1"), nil)
	env := startHub(t, HubConfig{}, Deps{Guests: guests})
	calls := &fakeCalls{}
	RegisterCalls(env.hub, leavingCalls{fakeCalls: calls, hub: env.hub})

	c := env.connectGuest(ctx, t, "tok")
	// Две команды подряд: leave и join, который выполняться уже не должен.
	send(ctx, t, c, `{"type":"call.leave","id":"l","payload":{"call_id":"`+testCallID+`"}}`)
	send(ctx, t, c, `{"type":"call.join","id":"j","payload":{}}`)
	var left dto.ChatRemovedPayload
	expect(ctx, t, c, dto.TypeChatRemoved, &left)
	if left.ChatID != 77 {
		t.Fatalf("leave frame = %+v", left)
	}
	expectAck(ctx, t, c, "l")
	expectClose(ctx, t, c, dto.CloseUnauthorized)
	waitFor(ctx, t, "guest unregistered", func() bool { return env.hub.connCount() == 0 })
	if got := calls.last(); got != "leave "+testCallID || calls.count() != 1 {
		t.Errorf("calls after leave = %v", calls.calls)
	}
}

// CloseGuestCall закрывает соединения гостей только этого звонка — после
// уже поставленных кадров; гости другого звонка и пользователи остаются.
// События пользователей (ToUser/ToUsers) гостям не приходят.
func TestGuest_CloseGuestCall(t *testing.T) {
	ctx := testCtx(t)
	other := testGuest("g3")
	other.Call.CallID = call.ID{2}
	guests := NewMockGuestAuthenticator(gomock.NewController(t))
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "t1").Return(testGuest("g1"), nil)
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "t2").Return(testGuest("g2"), nil)
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "t3").Return(other, nil)
	env := startHub(t, HubConfig{}, Deps{Guests: guests})

	g1 := env.connectGuest(ctx, t, "t1")
	g2 := env.connectGuest(ctx, t, "t2")
	g3 := env.connectGuest(ctx, t, "t3")
	u := env.connectUser(ctx, t, "tok", 7, 70)

	// Пользовательские события гостям не уходят (у гостя нет user_id: 0).
	env.hub.ToUsers(ctx, []int64{0, 7}, testEvent{chatID: 1})
	env.hub.ToUser(ctx, 0, testEvent{chatID: 2})
	expect(ctx, t, u, dto.TypeChatRemoved, nil)

	gc := env.hub.guestConns()
	ids := make([]realtime.ConnID, 0, len(gc))
	for _, c := range gc {
		ids = append(ids, c.id)
	}
	env.hub.ToConns(ctx, ids, testEvent{chatID: 9})
	env.hub.CloseGuestCall(ctx, call.ID{1})
	// Повтор и закрытие несуществующего места безвредны.
	env.hub.CloseGuestCall(ctx, call.ID{1})
	env.hub.CloseGuestPeer(ctx, "nobody")

	for _, c := range []*websocket.Conn{g1, g2} {
		var p dto.ChatRemovedPayload
		expect(ctx, t, c, dto.TypeChatRemoved, &p)
		if p.ChatID != 9 {
			t.Fatalf("frame before close = %+v (user events leaked?)", p)
		}
		expectClose(ctx, t, c, dto.CloseUnauthorized)
	}
	expect(ctx, t, g3, dto.TypeChatRemoved, nil)
	send(ctx, t, g3, `{"type":"ping","payload":{}}`)
	expect(ctx, t, g3, dto.TypePong, nil)
	send(ctx, t, u, `{"type":"ping","payload":{}}`)
	expect(ctx, t, u, dto.TypePong, nil)
}

// Закрытие, решённое снаружи во время команды гостя, ждёт её ответа.
func TestGuest_ExpelDuringCommandWaitsForReply(t *testing.T) {
	ctx := testCtx(t)
	guests := NewMockGuestAuthenticator(gomock.NewController(t))
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "tok").Return(testGuest("g1"), nil)
	env := startHub(t, HubConfig{}, Deps{Guests: guests})
	env.hub.Handle("test.slow", func(ctx context.Context, _ Client, _ json.RawMessage) (Ack, error) {
		env.hub.CloseGuestCall(ctx, call.ID{1}) // как конец звонка из чужой операции
		return Ack{}, nil
	}, AllowGuest())

	c := env.connectGuest(ctx, t, "tok")
	send(ctx, t, c, `{"type":"test.slow","id":"s","payload":{}}`)
	expectAck(ctx, t, c, "s")
	expectClose(ctx, t, c, dto.CloseUnauthorized)
}

// Вытеснение (4409) во время команды первой вкладки ждёт её ответа: ack на
// call.leave не теряется, затем — закрытие 4409.
func TestGuest_ReplaceDuringCommandKeepsAck(t *testing.T) {
	ctx := testCtx(t)
	guests := NewMockGuestAuthenticator(gomock.NewController(t))
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "tok").Return(testGuest("g1"), nil).Times(2)
	env := startHub(t, HubConfig{}, Deps{Guests: guests})
	env.hub.Handle("test.slow", func(ctx context.Context, c Client, _ json.RawMessage) (Ack, error) {
		// Ждём, пока вторая вкладка займёт место (register вытесняет эту).
		for {
			env.hub.mu.RLock()
			cur := env.hub.byPeer["g1"]
			env.hub.mu.RUnlock()
			if cur != nil && cur.id != c.ConnID {
				return Ack{}, nil
			}
			select {
			case <-ctx.Done():
				return Ack{}, ctx.Err()
			case <-time.After(5 * time.Millisecond):
			}
		}
	}, AllowGuest())

	a := env.connectGuest(ctx, t, "tok")
	send(ctx, t, a, `{"type":"test.slow","id":"l","payload":{}}`)
	b := env.connectGuest(ctx, t, "tok")
	expectAck(ctx, t, a, "l")
	expectClose(ctx, t, a, dto.CloseReplaced)
	send(ctx, t, b, `{"type":"ping","payload":{}}`)
	expect(ctx, t, b, dto.TypePong, nil)
}
