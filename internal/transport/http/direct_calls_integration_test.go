//go:build integration

package http

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws"
	wsdto "github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
)

func init() {
	frameDefs[wsdto.TypeCallRing] = "ServerCallRing"
}

// startDirectCallServer поднимает на addr сервер как в app (хаб, чат,
// звонки с записью в чат и общей уборкой Run) поверх pool. ringTimeout и
// sweep — 0 для значений по умолчанию.
func startDirectCallServer(
	ctx context.Context, t *testing.T, addr string, pool *postgres.Pool, authSvc *auth.Service, ringTimeout, sweep time.Duration,
) {
	t.Helper()
	members := postgres.NewChatMemberRepo(pool)
	hub, err := ws.NewHub(ws.Deps{Auth: authSvc, Members: members, PublicURL: "https://stream.example"}, ws.HubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	var signaling *calluc.Signaling
	chatSvc, err := chatuc.NewService(chatuc.Deps{
		Chats: postgres.NewChatRepo(pool), Members: members,
		Messages: postgres.NewChatMessageRepo(pool), Reactions: postgres.NewChatReactionRepo(pool),
		Tx: postgres.NewTransactor(pool), Events: hub, Calls: rosterFunc(func(ctx context.Context, chatID, userID int64) {
			signaling.RemoveUser(ctx, chatID, userID)
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	callSvc, err := calluc.NewService(calluc.Deps{
		Rooms: memory.NewCallStore(), Chats: postgres.NewChatRepo(pool), Members: members,
		Users: postgres.NewUserRepo(pool), RingTimeout: ringTimeout,
	})
	if err != nil {
		t.Fatal(err)
	}
	signaling, err = calluc.NewSignaling(calluc.SignalingDeps{
		Calls: callSvc, Events: hub, Members: members, UserChats: members, Records: chatSvc, SweepInterval: sweep,
	})
	if err != nil {
		t.Fatal(err)
	}
	ws.RegisterCalls(hub, signaling)

	host, port, _ := net.SplitHostPort(addr)
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, DefaultTimeouts(wsTestShutdownTimeout), 0, health.New(),
		signaling.Shutdown, hub.Shutdown)
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA:     handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		WS:      hub,
		WSGuest: hub.GuestHandler(),
		API:     &APIDeps{Auth: authSvc, Chats: chatSvc, Calls: callSvc, WSSessions: hub},
	})
	runCtx, stop := context.WithCancel(ctx)
	runErr := make(chan error, 1)
	runDone := make(chan struct{})
	go signaling.Run(runCtx)
	go func() {
		defer close(runDone)
		runErr <- srv.Run(runCtx)
	}()
	t.Cleanup(func() {
		stop()
		select {
		case <-runDone:
		case <-time.After(wsTestShutdownTimeout + time.Second):
		}
	})
	waitHealthy(ctx, t, "http://"+addr+"/healthz", runErr)
}

// TestDirectCalls_EndToEnd — личный вызов через настоящий сервер, хаб,
// сигнализацию и PostgreSQL: (а) вызов на две вкладки вызываемого, принятие
// с одной (вторая — answered_elsewhere), разговор, hangup и call_ended в чате;
// (б) таймаут вызова — no_answer обоим и call_missed от звонящего.
func TestDirectCalls_EndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), wsTestOverallTimeout)
	defer cancel()

	pool := startWSTestPostgres(ctx, t)
	addrAccept, addrTimeout := freeAddr(t), freeAddr(t)
	hasher, err := password.New(password.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	authSvc, err := auth.NewService(auth.Deps{
		Users: postgres.NewUserRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Invites: postgres.NewInviteRepo(pool), Tx: postgres.NewTransactor(pool), Hasher: hasher,
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, login := range []string{"anna", "boris", "vera"} {
		u, err := authSvc.CreateUser(ctx, login, login, "", wsTestPassword)
		if err != nil {
			t.Fatalf("create %s: %v", login, err)
		}
		ids[login] = u.ID
	}

	// directChat создаёт личный чат from → to (пустой: собеседник его ещё не
	// видит) и возвращает его.
	directChat := func(from *callClient, toID int64) dto.Chat {
		t.Helper()
		var c dto.Chat
		from.api(http.MethodPost, "/api/chats/direct", map[string]any{"user_id": toID}, 201, schemaChat, &c)
		from.expect(wsdto.TypeChatCreated, nil)
		return c
	}
	// invite — вызов: звонящему call.state (ringing) и ack с call_id, всем
	// вкладкам вызываемого — call.ring.
	invite := func(caller *callClient, chatID int64, id string, callee ...*callClient) wsdto.CallState {
		t.Helper()
		caller.cmd(wsdto.TypeCallInvite, id, map[string]any{"chat_id": chatID})
		var st wsdto.CallState
		caller.expect(wsdto.TypeCallState, &st)
		a := caller.ack(id)
		if st.State != wsdto.CallStateRinging || st.ChatID != chatID || len(st.Peers) != 1 || a.CallID == nil || *a.CallID != st.CallID {
			t.Fatalf("invite: state %+v, ack %+v", st, a)
		}
		for _, c := range callee {
			var ring wsdto.CallRingPayload
			c.expect(wsdto.TypeCallRing, &ring)
			if ring.CallID != st.CallID || ring.ChatID != chatID || ring.From.Id != caller.id ||
				ring.ExpiresAt.Before(st.StartedAt) {
				t.Fatalf("%s: call.ring %+v", c.name, ring)
			}
		}
		return st
	}
	// lastMessage — последнее сообщение чата (REST).
	lastMessage := func(c *callClient, chatID int64) dto.Message {
		t.Helper()
		var page dto.MessagePage
		c.api(http.MethodGet, fmt.Sprintf("/api/chats/%d/messages", chatID), nil, 200, schemaPage, &page)
		if len(page.Items) == 0 {
			t.Fatalf("chat %d has no messages", chatID)
		}
		return page.Items[len(page.Items)-1]
	}

	t.Run("accept on one of two tabs, then hangup", func(t *testing.T) {
		addr := addrAccept
		startDirectCallServer(ctx, t, addr, pool, authSvc, 0, 0)
		anna := newCallClient(ctx, t, addr, ids["anna"], "anna", "")
		boris1 := newCallClient(ctx, t, addr, ids["boris"], "boris", "")
		boris2 := newCallClient(ctx, t, addr, ids["boris"], "boris", boris1.token)
		all := []*callClient{anna, boris1, boris2}
		for _, c := range all {
			c.expect(wsdto.TypeReady, nil)
		}
		direct := directChat(anna, boris1.id)

		st := invite(anna, direct.Id, "i1", boris1, boris2)
		callID := st.CallID

		// Пока вызов не принят, сводки нет (ни в REST, ни кадром).
		var got dto.Chat
		anna.api(http.MethodGet, fmt.Sprintf("/api/chats/%d", direct.Id), nil, 200, schemaChat, &got)
		if got.Call != nil {
			t.Fatalf("Chat.call while ringing = %+v", got.Call)
		}

		// Принятие с первой вкладки.
		boris1.cmd(wsdto.TypeCallAccept, "a1", map[string]any{"call_id": callID})
		var pj wsdto.CallPeerPayload
		anna.expect(wsdto.TypeCallPeerJoined, &pj)
		if pj.Peer.UserId == nil || *pj.Peer.UserId != boris1.id {
			t.Fatalf("anna: peer.joined %+v", pj.Peer)
		}
		var annaActive wsdto.CallState
		anna.expect(wsdto.TypeCallState, &annaActive)
		if annaActive.State != wsdto.CallStateActive || len(annaActive.Peers) != 2 || annaActive.SelfPeerID != st.SelfPeerID ||
			annaActive.StartedAt.Before(st.StartedAt) {
			t.Fatalf("anna: active call.state %+v", annaActive)
		}
		var elsewhere wsdto.CallEndedPayload
		boris2.expect(wsdto.TypeCallEnded, &elsewhere)
		if elsewhere.Reason != wsdto.EndAnsweredElsewhere || elsewhere.CallID != callID || elsewhere.DurationSec != nil {
			t.Fatalf("boris2: call.ended %+v", elsewhere)
		}
		var borisState wsdto.CallState
		boris1.expect(wsdto.TypeCallState, &borisState)
		if borisState.State != wsdto.CallStateActive || len(borisState.Peers) != 2 {
			t.Fatalf("boris1: call.state %+v", borisState)
		}
		for _, c := range all {
			var s wsdto.CallSummaryPayload
			c.expect(wsdto.TypeCallSummary, &s)
			if s.ChatID != direct.Id || s.Call == nil || s.Call.Count != 2 || s.Call.CallId != callID {
				t.Fatalf("%s: call.summary %+v", c.name, s)
			}
		}
		boris1.ack("a1")

		// Вторая вкладка опоздала.
		boris2.cmd(wsdto.TypeCallAccept, "a2", map[string]any{"call_id": callID})
		var e wsdto.ErrorPayload
		boris2.expect(wsdto.TypeError, &e)
		if e.ID != "a2" || e.Code != wsdto.ErrCallEnded {
			t.Fatalf("late accept: %+v", e)
		}

		// hangup: обоим peer.left и call.ended с длительностью, сводка null,
		// call_ended в чат (вызываемому чат раскрывается chat.created).
		anna.cmd(wsdto.TypeCallLeave, "l1", map[string]any{"call_id": callID})
		for _, c := range []*callClient{anna, boris1} {
			var left wsdto.CallPeerLeftPayload
			c.expect(wsdto.TypeCallPeerLeft, &left)
			if left.Reason != wsdto.LeftByUser || left.PeerID != st.SelfPeerID {
				t.Fatalf("%s: peer.left %+v", c.name, left)
			}
			var ended wsdto.CallEndedPayload
			c.expect(wsdto.TypeCallEnded, &ended)
			if ended.Reason != wsdto.EndHangup || ended.DurationSec == nil || *ended.DurationSec < 0 {
				t.Fatalf("%s: call.ended %+v", c.name, ended)
			}
		}
		for _, c := range all {
			var s wsdto.CallSummaryPayload
			c.expect(wsdto.TypeCallSummary, &s)
			if s.Call != nil {
				t.Fatalf("%s: final call.summary %+v", c.name, s)
			}
		}
		for _, c := range all {
			if c != anna {
				c.expect(wsdto.TypeChatCreated, nil)
			}
			var msg wsdto.MessageNewPayload
			c.expect(wsdto.TypeMessageNew, &msg)
			if _, err := msg.Message.System.AsSystemCallEnded(); err != nil || msg.Message.AuthorId != anna.id ||
				msg.Message.ChatId != direct.Id {
				t.Fatalf("%s: call_ended message %+v (%v)", c.name, msg.Message, err)
			}
		}
		anna.ack("l1")
		for _, c := range all {
			c.quiet()
		}
		if _, err := lastMessage(boris1, direct.Id).System.AsSystemCallEnded(); err != nil {
			t.Fatalf("last message is not call_ended: %v", err)
		}
	})

	t.Run("no answer", func(t *testing.T) {
		addr := addrTimeout
		startDirectCallServer(ctx, t, addr, pool, authSvc, 500*time.Millisecond, 20*time.Millisecond)
		anna := newCallClient(ctx, t, addr, ids["anna"], "anna", "")
		vera := newCallClient(ctx, t, addr, ids["vera"], "vera", "")
		for _, c := range []*callClient{anna, vera} {
			c.expect(wsdto.TypeReady, nil)
		}
		direct := directChat(anna, vera.id)

		st := invite(anna, direct.Id, "i1", vera)
		for _, c := range []*callClient{anna, vera} {
			var ended wsdto.CallEndedPayload
			c.expect(wsdto.TypeCallEnded, &ended)
			if ended.Reason != wsdto.EndNoAnswer || ended.CallID != st.CallID || ended.DurationSec != nil {
				t.Fatalf("%s: call.ended %+v", c.name, ended)
			}
		}
		vera.expect(wsdto.TypeChatCreated, nil)
		for _, c := range []*callClient{anna, vera} {
			var msg wsdto.MessageNewPayload
			c.expect(wsdto.TypeMessageNew, &msg)
			missed, err := msg.Message.System.AsSystemCallMissed()
			if err != nil || missed.Reason != dto.SystemCallMissedReasonNoAnswer || msg.Message.AuthorId != anna.id {
				t.Fatalf("%s: call_missed message %+v (%v)", c.name, msg.Message, err)
			}
		}
		anna.quiet()
		vera.quiet()

		last := lastMessage(vera, direct.Id)
		if missed, err := last.System.AsSystemCallMissed(); err != nil || missed.Reason != dto.SystemCallMissedReasonNoAnswer ||
			last.AuthorId != anna.id {
			t.Fatalf("last message %+v (%v)", last, err)
		}
		// Вызова больше нет: принять его нельзя.
		vera.cmd(wsdto.TypeCallAccept, "a1", map[string]any{"call_id": st.CallID})
		var e wsdto.ErrorPayload
		vera.expect(wsdto.TypeError, &e)
		if e.Code != wsdto.ErrCallEnded {
			t.Fatalf("accept after timeout: %+v", e)
		}
	})
}
