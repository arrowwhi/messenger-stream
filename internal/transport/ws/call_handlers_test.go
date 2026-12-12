package ws

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
)

// fakeCalls — CallService: записывает вызовы и возвращает заданную ошибку.
type fakeCalls struct {
	mu    sync.Mutex
	calls []string
	err   error
	lost  []call.ConnID
	ready []call.Summary
	rings []call.RingStarted
}

func (f *fakeCalls) rec(format string, args ...any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
	return f.err
}

func (f *fakeCalls) setErr(err error) {
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

func (f *fakeCalls) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return ""
	}
	return f.calls[len(f.calls)-1]
}

func (f *fakeCalls) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeCalls) Join(_ context.Context, r calluc.JoinRequest) (call.ID, error) {
	return call.ID{0xab}, f.rec("join chat=%d user=%d conn=%t", r.ChatID, r.UserID, r.Conn != "")
}

func (f *fakeCalls) JoinGuest(_ context.Context, r calluc.GuestJoinRequest) (call.ID, error) {
	return r.CallID, f.rec("join.guest call=%x peer=%s name=%s conn=%t", r.CallID[:1], r.PeerID, r.Name, r.Conn != "")
}

func (f *fakeCalls) Leave(_ context.Context, _ call.ConnID, id call.ID) error {
	return f.rec("leave %s", id)
}

func (f *fakeCalls) Signal(_ context.Context, _ call.ConnID, id call.ID, to call.PeerID, k call.SignalKind, data []byte) error {
	return f.rec("signal %s to=%s kind=%s data=%s", id, to, k, data)
}

func (f *fakeCalls) SetMedia(_ context.Context, _ call.ConnID, id call.ID, muted, mic bool) error {
	return f.rec("media %s muted=%t mic=%t", id, muted, mic)
}

func (f *fakeCalls) StartScreen(_ context.Context, _ call.ConnID, id call.ID) error {
	return f.rec("screen.start %s", id)
}

func (f *fakeCalls) StopScreen(_ context.Context, _ call.ConnID, id call.ID) error {
	return f.rec("screen.stop %s", id)
}

func (f *fakeCalls) SendChat(_ context.Context, _ call.ConnID, id call.ID, cid call.ClientID, text string) error {
	return f.rec("chat %s client=%x text=%s", id, cid[:1], text)
}

func (f *fakeCalls) ConnectionLost(_ context.Context, conn call.ConnID) {
	f.mu.Lock()
	f.lost = append(f.lost, conn)
	f.mu.Unlock()
}

func (f *fakeCalls) UserReady(context.Context, int64) ([]call.Summary, []call.RingStarted, error) {
	return f.ready, f.rings, nil
}

func (f *fakeCalls) Invite(_ context.Context, r calluc.InviteRequest) (call.ID, error) {
	return call.ID{0xcd}, f.rec("invite chat=%d user=%d conn=%t", r.ChatID, r.UserID, r.Conn != "")
}

func (f *fakeCalls) Accept(_ context.Context, r calluc.AcceptRequest) error {
	return f.rec("accept %s user=%d conn=%t", r.CallID, r.UserID, r.Conn != "")
}

func (f *fakeCalls) Decline(_ context.Context, conn call.ConnID, userID int64, id call.ID) error {
	return f.rec("decline %s user=%d conn=%t", id, userID, conn != "")
}

func (f *fakeCalls) Cancel(_ context.Context, userID int64, id call.ID) error {
	return f.rec("cancel %s user=%d", id, userID)
}

const (
	testCallID = "0b0b0b0b-0000-4000-8000-000000000001"
	testPeerID = "AAECAwQFBgcICQoLDA0ODw"
)

func startCallHub(t *testing.T, cfg HubConfig, deps Deps) (*testEnv, *fakeCalls) {
	t.Helper()
	calls := &fakeCalls{}
	env := startHub(t, cfg, deps)
	RegisterCalls(env.hub, calls)
	return env, calls
}

func TestCalls_Commands(t *testing.T) {
	ctx := testCtx(t)
	env, calls := startCallHub(t, HubConfig{}, Deps{})
	c := env.connectUser(ctx, t, "tok", 7, 70)

	send(ctx, t, c, `{"type":"call.join","id":"j1","payload":{"chat_id":10}}`)
	ack := expectAck(ctx, t, c, "j1")
	if ack.CallID == nil || call.ID(*ack.CallID) != (call.ID{0xab}) {
		t.Errorf("ack call_id = %v", ack.CallID)
	}
	if got := calls.last(); got != "join chat=10 user=7 conn=true" {
		t.Errorf("join call = %q", got)
	}

	send(ctx, t, c, `{"type":"call.invite","id":"i1","payload":{"chat_id":11}}`)
	ack = expectAck(ctx, t, c, "i1")
	if ack.CallID == nil || call.ID(*ack.CallID) != (call.ID{0xcd}) {
		t.Errorf("invite ack call_id = %v", ack.CallID)
	}
	if got := calls.last(); got != "invite chat=11 user=7 conn=true" {
		t.Errorf("invite call = %q", got)
	}

	ok := []struct{ frame, want string }{
		{`{"type":"call.leave","id":"x","payload":{"call_id":"` + testCallID + `"}}`, "leave " + testCallID},
		{
			`{"type":"call.signal","id":"x","payload":{"call_id":"` + testCallID + `","to_peer_id":"` + testPeerID + `","kind":"description","data":{"type":"offer","sdp":"v=0"}}}`,
			"signal " + testCallID + " to=" + testPeerID + ` kind=description data={"type":"offer","sdp":"v=0"}`,
		},
		{
			`{"type":"call.signal","id":"x","payload":{"call_id":"` + testCallID + `","to_peer_id":"` + testPeerID + `","kind":"candidate","data":null}}`,
			"signal " + testCallID + " to=" + testPeerID + " kind=candidate data=null",
		},
		{
			`{"type":"call.media","id":"x","payload":{"call_id":"` + testCallID + `","muted":false,"mic_available":false}}`,
			"media " + testCallID + " muted=false mic=false",
		},
		{`{"type":"call.screen.start","id":"x","payload":{"call_id":"` + testCallID + `"}}`, "screen.start " + testCallID},
		{`{"type":"call.screen.stop","id":"x","payload":{"call_id":"` + testCallID + `"}}`, "screen.stop " + testCallID},
		{`{"type":"call.accept","id":"x","payload":{"call_id":"` + testCallID + `"}}`, "accept " + testCallID + " user=7 conn=true"},
		{`{"type":"call.decline","id":"x","payload":{"call_id":"` + testCallID + `"}}`, "decline " + testCallID + " user=7 conn=true"},
		{`{"type":"call.cancel","id":"x","payload":{"call_id":"` + testCallID + `"}}`, "cancel " + testCallID + " user=7"},
		{
			`{"type":"call.chat.send","id":"x","payload":{"call_id":"` + testCallID + `","client_id":"0f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11","text":"привет"}}`,
			"chat " + testCallID + " client=0f text=привет",
		},
	}
	for _, tc := range ok {
		send(ctx, t, c, tc.frame)
		if a := expectAck(ctx, t, c, "x"); a.CallID != nil {
			t.Errorf("%s: unexpected call_id in ack", tc.want)
		}
		if got := calls.last(); got != tc.want {
			t.Errorf("call = %q, want %q", got, tc.want)
		}
	}

	before := calls.count()
	bad := []string{
		`{"type":"call.join","id":"b","payload":{}}`,
		`{"type":"call.join","id":"b","payload":{"chat_id":0}}`,
		`{"type":"call.join","id":"b","payload":{"chat_id":"10"}}`,
		`{"type":"call.leave","id":"b","payload":{}}`,
		`{"type":"call.leave","id":"b","payload":{"call_id":"nope"}}`,
		`{"type":"call.signal","id":"b","payload":{"call_id":"` + testCallID + `","to_peer_id":"short","kind":"candidate","data":null}}`,
		`{"type":"call.signal","id":"b","payload":{"call_id":"` + testCallID + `","to_peer_id":"` + testPeerID + `","kind":"offer","data":null}}`,
		`{"type":"call.signal","id":"b","payload":{"call_id":"` + testCallID + `","to_peer_id":"` + testPeerID + `","kind":"candidate","data":"x"}}`,
		`{"type":"call.signal","id":"b","payload":{"call_id":"` + testCallID + `","to_peer_id":"` + testPeerID + `","kind":"candidate"}}`,
		`{"type":"call.media","id":"b","payload":{"call_id":"` + testCallID + `","muted":true}}`,
		`{"type":"call.chat.send","id":"b","payload":{"call_id":"` + testCallID + `","client_id":"0f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11","text":"   "}}`,
		`{"type":"call.chat.send","id":"b","payload":{"call_id":"` + testCallID + `","text":"привет"}}`,
		`{"type":"call.invite","id":"b","payload":{}}`,
		`{"type":"call.invite","id":"b","payload":{"chat_id":-1}}`,
		`{"type":"call.accept","id":"b","payload":{}}`,
		`{"type":"call.decline","id":"b","payload":{"call_id":"nope"}}`,
		`{"type":"call.cancel","id":"b","payload":{"call_id":"00000000-0000-0000-0000-000000000000"}}`,
	}
	for _, frame := range bad {
		send(ctx, t, c, frame)
		expectError(ctx, t, c, "b", dto.ErrBadRequest)
	}
	if calls.count() != before {
		t.Errorf("bad frames reached the service: %v", calls.calls[before:])
	}
}

// Ошибки сценария переводятся в коды протокола.
func TestCalls_ErrorCodes(t *testing.T) {
	ctx := testCtx(t)
	env, calls := startCallHub(t, HubConfig{}, Deps{})
	c := env.connectUser(ctx, t, "tok", 7, 70)
	leave := `{"type":"call.leave","id":"e","payload":{"call_id":"` + testCallID + `"}}`
	for _, tc := range []struct {
		err  error
		code dto.ErrorCode
	}{
		{chat.ErrChatNotFound, dto.ErrNotFound},
		{chat.ErrNotMember, dto.ErrForbidden},
		{call.ErrCallNotFound, dto.ErrNotFound},
		{call.ErrPeerNotFound, dto.ErrNotFound},
		{call.ErrNotInCall, dto.ErrNotInCall},
		{call.ErrRoomFull, dto.ErrRoomFull},
		{call.ErrScreenBusy, dto.ErrScreenBusy},
		{call.ErrGuestScreen, dto.ErrForbidden},
		{call.ErrChatForbidden, dto.ErrForbidden},
		{call.ErrCallNotActive, dto.ErrBusy},
		{call.ErrUnavailable, dto.ErrCallEnded},
		{call.ErrPeerOverloaded, dto.ErrRateLimited},
		{call.ErrBusy, dto.ErrBusy},
		{call.ErrCallEnded, dto.ErrCallEnded},
		{call.ErrNotDirect, dto.ErrBadRequest},
		{call.ErrNotCallee, dto.ErrForbidden},
		{errors.New("boom"), dto.ErrInternal},
	} {
		calls.setErr(tc.err)
		send(ctx, t, c, leave)
		expectError(ctx, t, c, "e", tc.code)
	}
}

// Гостю доступны join {}, leave, signal, media, chat.send; показ экрана и
// typing — нет. Вход гостя — в звонок его сессии, chat_id — bad_request.
func TestCalls_GuestAccess(t *testing.T) {
	ctx := testCtx(t)
	guests := NewMockGuestAuthenticator(gomock.NewController(t))
	guests.EXPECT().AuthenticateGuest(gomock.Any(), "tok").Return(testGuest("g1"), nil)
	env, calls := startCallHub(t, HubConfig{}, Deps{Guests: guests})
	c := dial(ctx, t, env.url+"/ws/guest", "")
	send(ctx, t, c, `{"type":"guest.auth","payload":{"guest_token":"tok"}}`)
	expect(ctx, t, c, dto.TypeReady, nil)

	send(ctx, t, c, `{"type":"call.join","id":"j","payload":{"chat_id":5}}`)
	expectError(ctx, t, c, "j", dto.ErrBadRequest)
	send(ctx, t, c, `{"type":"call.join","id":"j","payload":{}}`)
	ack := expectAck(ctx, t, c, "j")
	if ack.CallID == nil || call.ID(*ack.CallID) != (call.ID{1}) {
		t.Errorf("guest join ack call_id = %v", ack.CallID)
	}
	if got := calls.last(); got != "join.guest call=01 peer=g1 name=Гость conn=true" {
		t.Errorf("guest join = %q", got)
	}
	for _, frame := range []string{
		`{"type":"call.screen.start","id":"s","payload":{"call_id":"` + testCallID + `"}}`,
		`{"type":"call.screen.stop","id":"s","payload":{"call_id":"` + testCallID + `"}}`,
		`{"type":"typing","id":"s","payload":{"chat_id":5}}`,
	} {
		send(ctx, t, c, frame)
		expectError(ctx, t, c, "s", dto.ErrForbidden)
	}
	// Незнакомое и повторный guest.auth — bad_request.
	send(ctx, t, c, `{"type":"guest.auth","id":"b","payload":{"guest_token":"tok"}}`)
	expectError(ctx, t, c, "b", dto.ErrBadRequest)
	// Личный вызов гостю недоступен.
	for _, frame := range []string{
		`{"type":"call.invite","id":"v","payload":{"chat_id":10}}`,
		`{"type":"call.accept","id":"v","payload":{"call_id":"` + testCallID + `"}}`,
		`{"type":"call.decline","id":"v","payload":{"call_id":"` + testCallID + `"}}`,
		`{"type":"call.cancel","id":"v","payload":{"call_id":"` + testCallID + `"}}`,
	} {
		send(ctx, t, c, frame)
		expectError(ctx, t, c, "v", dto.ErrForbidden)
	}
	for _, frame := range []string{
		`{"type":"call.leave","id":"ok","payload":{"call_id":"` + testCallID + `"}}`,
		`{"type":"call.media","id":"ok","payload":{"call_id":"` + testCallID + `","muted":true,"mic_available":true}}`,
		`{"type":"call.signal","id":"ok","payload":{"call_id":"` + testCallID + `","to_peer_id":"` + testPeerID + `","kind":"candidate","data":null}}`,
		`{"type":"call.chat.send","id":"ok","payload":{"call_id":"` + testCallID + `","client_id":"0f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11","text":"hi"}}`,
	} {
		send(ctx, t, c, frame)
		expectAck(ctx, t, c, "ok")
	}
	if calls.count() != 5 {
		t.Errorf("guest calls = %v", calls.calls)
	}
}

// Отключение соединения — ConnectionLost с его id; ready — звонки из сервиса.
func TestCalls_DisconnectAndReady(t *testing.T) {
	ctx := testCtx(t)
	env, calls := startCallHub(t, HubConfig{}, Deps{})
	calls.ready = []call.Summary{{
		CallID: call.ID{1}, ChatID: 10, Kind: call.KindGroup, StartedAt: time.Now(),
		Participants: []call.Participant{{PeerID: testPeerID, UserID: 3, Name: "Вера"}},
	}}
	expires := time.Date(2026, 12, 11, 15, 0, 45, 0, time.UTC)
	calls.rings = []call.RingStarted{{
		CallID: call.ID{2}, ChatID: 20, CallerID: 3, CalleeID: 7,
		From: user.User{ID: 3, Login: "vera", Name: "Вера"}, ExpiresAt: expires,
	}}
	env.auth.add("tok", 7, 70)
	c := dial(ctx, t, env.url+"/ws", "tok")
	var ready dto.ReadyPayload
	expect(ctx, t, c, dto.TypeReady, &ready)
	if len(ready.Calls) != 1 || ready.Calls[0].ChatId != 10 || ready.Calls[0].Count != 1 || len(ready.Ringing) != 1 {
		t.Fatalf("ready = %+v", ready)
	}
	if r := ready.Ringing[0]; call.ID(r.CallID) != (call.ID{2}) || r.ChatID != 20 || r.From.Id != 3 || !r.ExpiresAt.Equal(expires) {
		t.Errorf("ready.ringing = %+v", r)
	}
	ids := env.hub.connIDs(7)
	_ = c.CloseNow()
	waitFor(ctx, t, "ConnectionLost", func() bool {
		calls.mu.Lock()
		defer calls.mu.Unlock()
		return len(calls.lost) == 1
	})
	if len(ids) != 1 || calls.lost[0] != call.ConnID(ids[0]) {
		t.Errorf("lost = %v, conns = %v", calls.lost, ids)
	}
}

// call.signal расходует свой лимит, а не общий: пачка ICE-кандидатов не
// отнимает частоту у остальных команд, и наоборот.
func TestCalls_SignalOwnRateLimit(t *testing.T) {
	ctx := testCtx(t)
	env, _ := startCallHub(t, HubConfig{
		RateLimit: 0.001, RateBurst: 2,
		SignalRateLimit: 0.001, SignalRateBurst: 5,
		StrikeLimit: 10, StrikeWindow: time.Minute,
	}, Deps{})
	c := env.connectUser(ctx, t, "tok", 7, 70)
	sig := `{"type":"call.signal","id":"s","payload":{"call_id":"` + testCallID + `","to_peer_id":"` + testPeerID + `","kind":"candidate","data":null}}`
	for range 5 {
		send(ctx, t, c, sig)
		expectAck(ctx, t, c, "s")
	}
	send(ctx, t, c, sig)
	expectError(ctx, t, c, "s", dto.ErrRateLimited)
	// Общий лимит не тронут.
	send(ctx, t, c, `{"type":"ping","id":"p1","payload":{}}`)
	expect(ctx, t, c, dto.TypePong, nil)
	expectAck(ctx, t, c, "p1")
	send(ctx, t, c, `{"type":"ping","id":"p2","payload":{}}`)
	expect(ctx, t, c, dto.TypePong, nil)
	expectAck(ctx, t, c, "p2")
	send(ctx, t, c, `{"type":"ping","id":"p3","payload":{}}`)
	expectError(ctx, t, c, "p3", dto.ErrRateLimited)
}

// Установка mesh на 5 мест с лимитами по умолчанию: новичок шлёт offer и
// пачку ICE-кандидатов каждому из четырёх, плюс join, media и ping — ни
// одного rate_limited.
func TestCalls_MeshSetupFitsDefaultLimits(t *testing.T) {
	ctx := testCtx(t)
	env, _ := startCallHub(t, HubConfig{}, Deps{})
	c := env.connectUser(ctx, t, "tok", 7, 70)
	send(ctx, t, c, `{"type":"call.join","id":"j","payload":{"chat_id":10}}`)
	expectAck(ctx, t, c, "j")
	send(ctx, t, c, `{"type":"call.media","id":"m","payload":{"call_id":"`+testCallID+`","muted":false,"mic_available":true}}`)
	expectAck(ctx, t, c, "m")
	// 4 соединения × (offer + 20 кандидатов + конец кандидатов), дважды
	// (ICE restart после смены сети) — всё подряд, без пауз. Обычно
	// кандидатов на соединение 3–10 (host, srflx, relay по UDP/TCP/TLS).
	const perPeer = 22
	n := 0
	for round := range 2 {
		for range 4 * perPeer {
			n++
			id := fmt.Sprintf("s%d-%d", round, n)
			send(ctx, t, c, `{"type":"call.signal","id":"`+id+`","payload":{"call_id":"`+testCallID+`","to_peer_id":"`+testPeerID+`","kind":"candidate","data":{"candidate":"x"}}}`)
			expectAck(ctx, t, c, id)
		}
	}
	send(ctx, t, c, `{"type":"ping","id":"p","payload":{}}`)
	expect(ctx, t, c, dto.TypePong, nil)
	expectAck(ctx, t, c, "p")
}
