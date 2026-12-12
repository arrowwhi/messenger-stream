package call_test

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"testing/iotest"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
	"github.com/arrowwhi/messenger-stream/internal/usecase/call/mocks"
)

var (
	now     = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	ctxTest = context.Background()
	errDB   = errors.New("db is down")
	anna    = user.User{ID: 1, Login: "anna", Name: "Анна"}
	group   = chat.Chat{ID: 10, Type: chat.TypeGroup, Title: "Друзья"}
	direct  = chat.Chat{ID: 20, Type: chat.TypeDirect, DirectUserLo: 1, DirectUserHi: 2}

	peerIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	uuidV4Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

// seqReader отдаёт байты 0, 1, 2, … — предсказуемый источник случайности.
type seqReader struct{ next byte }

func (r *seqReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.next
		r.next++
	}
	return len(p), nil
}

type env struct {
	svc     *calluc.Service
	rooms   *mocks.MockStore
	chats   *mocks.MockChatReader
	members *mocks.MockMemberReader
	users   *mocks.MockUserReader
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctrl := gomock.NewController(t)
	e := &env{
		rooms:   mocks.NewMockStore(ctrl),
		chats:   mocks.NewMockChatReader(ctrl),
		members: mocks.NewMockMemberReader(ctrl),
		users:   mocks.NewMockUserReader(ctrl),
	}
	svc, err := calluc.NewService(calluc.Deps{
		Rooms: e.rooms, Chats: e.chats, Members: e.members, Users: e.users,
		Now:    func() time.Time { return now },
		Random: &seqReader{},
	})
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	return e
}

func TestNewService(t *testing.T) {
	if _, err := calluc.NewService(calluc.Deps{}); err == nil {
		t.Error("NewService without deps must fail")
	}
}

func TestJoinGroup(t *testing.T) {
	e := newEnv(t)
	want := call.JoinResult{Self: call.Peer{ID: "x"}}
	gomock.InOrder(
		e.chats.EXPECT().Get(gomock.Any(), group.ID).Return(group, nil),
		e.members.EXPECT().Get(gomock.Any(), group.ID, anna.ID).Return(chat.Member{ChatID: group.ID, UserID: anna.ID}, nil),
		e.users.EXPECT().ByID(gomock.Any(), anna.ID).Return(anna, nil),
		e.rooms.EXPECT().Join(gomock.Any()).DoAndReturn(func(in call.JoinInput) (call.JoinResult, error) {
			if in.ChatID != group.ID || in.Kind != call.KindGroup || in.Title != "Друзья" || !in.Now.Equal(now) {
				t.Errorf("JoinInput = %+v", in)
			}
			p := in.Peer
			if p.UserID != anna.ID || p.Name != "Анна" || p.ConnID != "conn-1" || p.IsGuest || !p.MicAvailable || p.Muted {
				t.Errorf("Peer = %+v", p)
			}
			if !peerIDPattern.MatchString(string(p.ID)) {
				t.Errorf("peer id %q does not match the contract", p.ID)
			}
			if !uuidV4Pattern.MatchString(in.NewCallID.String()) {
				t.Errorf("call id %s is not a UUID v4", in.NewCallID)
			}
			return want, nil
		}),
	)
	got, err := e.svc.Join(ctxTest, calluc.JoinRequest{ChatID: group.ID, UserID: anna.ID, Conn: "conn-1"})
	if err != nil || got.Self.ID != "x" {
		t.Errorf("Join = %+v, %v", got, err)
	}
}

func TestJoinDirect(t *testing.T) {
	e := newEnv(t)
	e.chats.EXPECT().Get(gomock.Any(), direct.ID).Return(direct, nil)
	e.members.EXPECT().Get(gomock.Any(), direct.ID, anna.ID).Return(chat.Member{}, nil)
	e.users.EXPECT().ByID(gomock.Any(), anna.ID).Return(anna, nil)
	e.rooms.EXPECT().Join(gomock.Any()).DoAndReturn(func(in call.JoinInput) (call.JoinResult, error) {
		if in.Kind != call.KindDirect || in.Title != "" {
			t.Errorf("JoinInput = %+v", in)
		}
		return call.JoinResult{}, call.ErrCallNotFound
	})
	if _, err := e.svc.Join(ctxTest, calluc.JoinRequest{ChatID: direct.ID, UserID: anna.ID, Conn: "c"}); !errors.Is(err, call.ErrCallNotFound) {
		t.Errorf("Join direct without call = %v", err)
	}
}

func TestJoinErrorsPassThrough(t *testing.T) {
	req := calluc.JoinRequest{ChatID: group.ID, UserID: anna.ID, Conn: "c"}

	t.Run("chat not found", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().Get(gomock.Any(), group.ID).Return(chat.Chat{}, chat.ErrChatNotFound)
		if _, err := e.svc.Join(ctxTest, req); !errors.Is(err, chat.ErrChatNotFound) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("not a member", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().Get(gomock.Any(), group.ID).Return(group, nil)
		e.members.EXPECT().Get(gomock.Any(), group.ID, anna.ID).Return(chat.Member{}, chat.ErrNotMember)
		if _, err := e.svc.Join(ctxTest, req); !errors.Is(err, chat.ErrNotMember) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("user lookup", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().Get(gomock.Any(), group.ID).Return(group, nil)
		e.members.EXPECT().Get(gomock.Any(), group.ID, anna.ID).Return(chat.Member{}, nil)
		e.users.EXPECT().ByID(gomock.Any(), anna.ID).Return(user.User{}, errDB)
		if _, err := e.svc.Join(ctxTest, req); !errors.Is(err, errDB) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("room full", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().Get(gomock.Any(), group.ID).Return(group, nil)
		e.members.EXPECT().Get(gomock.Any(), group.ID, anna.ID).Return(chat.Member{}, nil)
		e.users.EXPECT().ByID(gomock.Any(), anna.ID).Return(anna, nil)
		e.rooms.EXPECT().Join(gomock.Any()).Return(call.JoinResult{}, call.ErrRoomFull)
		if _, err := e.svc.Join(ctxTest, req); !errors.Is(err, call.ErrRoomFull) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("random fails", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		chats, members, users := mocks.NewMockChatReader(ctrl), mocks.NewMockMemberReader(ctrl), mocks.NewMockUserReader(ctrl)
		svc, _ := calluc.NewService(calluc.Deps{
			Rooms: mocks.NewMockStore(ctrl), Chats: chats, Members: members, Users: users,
			Random: iotest.ErrReader(errDB),
		})
		chats.EXPECT().Get(gomock.Any(), group.ID).Return(group, nil)
		members.EXPECT().Get(gomock.Any(), group.ID, anna.ID).Return(chat.Member{}, nil)
		users.EXPECT().ByID(gomock.Any(), anna.ID).Return(anna, nil)
		if _, err := svc.Join(ctxTest, req); !errors.Is(err, errDB) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestJoinGuest(t *testing.T) {
	e := newEnv(t)
	id := call.ID{7}
	e.rooms.EXPECT().JoinGuest(id, call.Peer{
		ID: "guest-peer-id-0001", ConnID: "g1", IsGuest: true, Name: "Катя", MicAvailable: true,
	}, now).Return(call.JoinResult{Self: call.Peer{ID: "guest-peer-id-0001"}}, nil)
	res, err := e.svc.JoinGuest(ctxTest, calluc.GuestJoinRequest{CallID: id, PeerID: "guest-peer-id-0001", Name: "Катя", Conn: "g1"})
	if err != nil || res.Self.ID != "guest-peer-id-0001" {
		t.Errorf("JoinGuest = %+v, %v", res, err)
	}
}

// Остальные методы — тонкие обёртки: проверяется, что вызов доходит до
// хранилища с текущим временем и результат возвращается как есть.
func TestPassThrough(t *testing.T) {
	e := newEnv(t)
	id := call.ID{7}
	room := &call.Snapshot{ID: id}
	res := call.Result{Room: room}

	e.rooms.EXPECT().Leave(call.ConnID("c"), id, now).Return(res, nil)
	e.rooms.EXPECT().SetMedia(call.ConnID("c"), id, true, false).Return(res, nil)
	e.rooms.EXPECT().StartScreen(call.ConnID("c"), id).Return(call.Result{}, call.ErrScreenBusy)
	e.rooms.EXPECT().StopScreen(call.ConnID("c"), id).Return(res, nil)
	e.rooms.EXPECT().AppendChat(call.ConnID("c"), id, call.ClientID{1}, " текст ", now).
		Return(call.ChatResult{Added: true}, nil)
	e.rooms.EXPECT().ConnectionLost(call.ConnID("c"), now).Return(res)
	e.rooms.EXPECT().ExpireLost(now).Return([]call.Result{res})
	e.rooms.EXPECT().RemoveUser(int64(10), int64(1), now).Return(res)
	e.rooms.EXPECT().Summaries([]int64{10, 20}).Return([]call.Summary{{ChatID: 10}})
	e.rooms.EXPECT().Seat(call.ConnID("c")).Return(call.Seat{CallID: id}, true)

	if got, err := e.svc.Leave(ctxTest, "c", id); err != nil || got.Room != room {
		t.Errorf("Leave = %+v, %v", got, err)
	}
	if got, err := e.svc.SetMedia(ctxTest, "c", id, true, false); err != nil || got.Room != room {
		t.Errorf("SetMedia = %+v, %v", got, err)
	}
	if _, err := e.svc.StartScreen(ctxTest, "c", id); !errors.Is(err, call.ErrScreenBusy) {
		t.Errorf("StartScreen = %v", err)
	}
	if got, err := e.svc.StopScreen(ctxTest, "c", id); err != nil || got.Room != room {
		t.Errorf("StopScreen = %+v, %v", got, err)
	}
	if got, err := e.svc.SendChat(ctxTest, "c", id, call.ClientID{1}, " текст "); err != nil || !got.Added {
		t.Errorf("SendChat = %+v, %v", got, err)
	}
	if got := e.svc.ConnectionLost(ctxTest, "c"); got.Room != room {
		t.Errorf("ConnectionLost = %+v", got)
	}
	if got := e.svc.ExpireLost(ctxTest); len(got) != 1 {
		t.Errorf("ExpireLost = %+v", got)
	}
	if got := e.svc.RemoveUser(ctxTest, 10, 1); got.Room != room {
		t.Errorf("RemoveUser = %+v", got)
	}
	if got := e.svc.ActiveCalls(ctxTest, []int64{10, 20}); len(got) != 1 {
		t.Errorf("ActiveCalls = %+v", got)
	}
	if seat, ok := e.svc.Seat(ctxTest, "c"); !ok || seat.CallID != id {
		t.Errorf("Seat = %+v, %v", seat, ok)
	}
}

func TestSnapshot(t *testing.T) {
	e := newEnv(t)
	id := call.ID{7}
	e.rooms.EXPECT().Snapshot(id).Return(call.Snapshot{ID: id}, true)
	e.rooms.EXPECT().Snapshot(call.ID{8}).Return(call.Snapshot{}, false)
	if snap, err := e.svc.Snapshot(ctxTest, id); err != nil || snap.ID != id {
		t.Errorf("Snapshot = %+v, %v", snap, err)
	}
	if _, err := e.svc.Snapshot(ctxTest, call.ID{8}); !errors.Is(err, call.ErrCallNotFound) {
		t.Errorf("missing Snapshot = %v", err)
	}
}

// С настоящим источником случайности идентификаторы соответствуют контракту и
// не повторяются.
func TestDefaultRandomIDs(t *testing.T) {
	ctrl := gomock.NewController(t)
	chats, members, users, rooms := mocks.NewMockChatReader(ctrl), mocks.NewMockMemberReader(ctrl),
		mocks.NewMockUserReader(ctrl), mocks.NewMockStore(ctrl)
	svc, err := calluc.NewService(calluc.Deps{Rooms: rooms, Chats: chats, Members: members, Users: users})
	if err != nil {
		t.Fatal(err)
	}
	chats.EXPECT().Get(gomock.Any(), group.ID).Return(group, nil).Times(2)
	members.EXPECT().Get(gomock.Any(), group.ID, anna.ID).Return(chat.Member{}, nil).Times(2)
	users.EXPECT().ByID(gomock.Any(), anna.ID).Return(anna, nil).Times(2)
	var seen []call.JoinInput
	rooms.EXPECT().Join(gomock.Any()).DoAndReturn(func(in call.JoinInput) (call.JoinResult, error) {
		seen = append(seen, in)
		return call.JoinResult{}, nil
	}).Times(2)
	for range 2 {
		if _, err := svc.Join(ctxTest, calluc.JoinRequest{ChatID: group.ID, UserID: anna.ID}); err != nil {
			t.Fatal(err)
		}
	}
	for _, in := range seen {
		if !peerIDPattern.MatchString(string(in.Peer.ID)) || !uuidV4Pattern.MatchString(in.NewCallID.String()) {
			t.Errorf("ids %q, %s do not match the contract", in.Peer.ID, in.NewCallID)
		}
		if in.Now.IsZero() {
			t.Error("default clock not set")
		}
	}
	if seen[0].Peer.ID == seen[1].Peer.ID || seen[0].NewCallID == seen[1].NewCallID {
		t.Error("random ids repeat")
	}
}

func TestInvite(t *testing.T) {
	e := newEnv(t)
	e.chats.EXPECT().Get(gomock.Any(), direct.ID).Return(direct, nil)
	e.members.EXPECT().Get(gomock.Any(), direct.ID, anna.ID).Return(chat.Member{}, nil)
	e.users.EXPECT().ByID(gomock.Any(), anna.ID).Return(anna, nil)
	e.rooms.EXPECT().Invite(gomock.Any()).DoAndReturn(func(in call.InviteInput) (call.JoinResult, error) {
		if in.ChatID != direct.ID || in.CalleeID != 2 || in.Peer.UserID != anna.ID || in.Peer.Name != anna.Name ||
			in.From != anna || !in.Now.Equal(now) || !in.RingExpiresAt.Equal(now.Add(call.RingTimeout)) ||
			!peerIDPattern.MatchString(string(in.Peer.ID)) || !uuidV4Pattern.MatchString(in.NewCallID.String()) {
			t.Errorf("InviteInput = %+v", in)
		}
		return call.JoinResult{}, nil
	})
	if _, err := e.svc.Invite(ctxTest, calluc.InviteRequest{ChatID: direct.ID, UserID: anna.ID, Conn: "c"}); err != nil {
		t.Fatal(err)
	}

	// Группа — не личный чат: до хранилища не доходит.
	e.chats.EXPECT().Get(gomock.Any(), group.ID).Return(group, nil)
	e.members.EXPECT().Get(gomock.Any(), group.ID, anna.ID).Return(chat.Member{}, nil)
	if _, err := e.svc.Invite(ctxTest, calluc.InviteRequest{ChatID: group.ID, UserID: anna.ID}); !errors.Is(err, call.ErrNotDirect) {
		t.Errorf("Invite group = %v, want ErrNotDirect", err)
	}
}

func TestRinging(t *testing.T) {
	e := newEnv(t)
	snap := call.Snapshot{ID: call.ID{1}, ChatID: direct.ID, CallerID: anna.ID, CalleeID: 2, RingExpiresAt: now}
	e.rooms.EXPECT().Ringing(int64(2)).Return([]call.Snapshot{snap})
	e.users.EXPECT().ByID(gomock.Any(), anna.ID).Return(anna, nil)
	got, err := e.svc.Ringing(ctxTest, 2)
	if err != nil || len(got) != 1 || got[0].From != anna || got[0].CallID != snap.ID || !got[0].ExpiresAt.Equal(now) {
		t.Errorf("Ringing = %+v, %v", got, err)
	}

	e.rooms.EXPECT().Ringing(int64(2)).Return([]call.Snapshot{snap})
	e.users.EXPECT().ByID(gomock.Any(), anna.ID).Return(user.User{}, errDB)
	if _, err := e.svc.Ringing(ctxTest, 2); !errors.Is(err, errDB) {
		t.Errorf("Ringing profile error = %v", err)
	}
	e.rooms.EXPECT().Ringing(int64(3)).Return(nil)
	if got, err := e.svc.Ringing(ctxTest, 3); err != nil || got != nil {
		t.Errorf("Ringing none = %+v, %v", got, err)
	}
}
