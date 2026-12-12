package chat_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
	"github.com/arrowwhi/messenger-stream/internal/usecase/chat/mocks"
)

const (
	anna   = int64(1)
	boris  = int64(2)
	vera   = int64(3)
	gleb   = int64(4)
	chatID = int64(10)
)

var (
	ctxTest = context.Background()
	t0      = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	errDB   = errors.New("db is down")

	group  = chat.Chat{ID: chatID, Type: chat.TypeGroup, Title: "Друзья", OwnerID: anna, LastMessageID: 100, CreatedAt: t0}
	direct = chat.Chat{ID: chatID, Type: chat.TypeDirect, OwnerID: anna, DirectUserLo: anna, DirectUserHi: boris, CreatedAt: t0}
)

// published — один вызов Publisher.
type published struct {
	method string // ToUser | ToUsers | RemoveUser | ContactsChanged
	to     []int64
	event  realtime.Event
}

type env struct {
	svc       *chatuc.Service
	chats     *mocks.MockChatStore
	members   *mocks.MockMemberStore
	messages  *mocks.MockMessageStore
	reactions *mocks.MockReactionStore
	tx        *mocks.MockTransactor
	calls     *mocks.MockCallRoster

	// attempts — сколько раз транзакция вызывает fn (повтор при deadlock).
	attempts int
	// txErr — ошибка фиксации после успешной fn.
	txErr error
	// afterCommit — вызывается после успешной фиксации (например, отмена
	// контекста запроса: клиент оборвал соединение).
	afterCommit func()
	// log — все публикации и вызовы CallRoster по порядку.
	log []published
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctrl := gomock.NewController(t)
	e := &env{
		chats:     mocks.NewMockChatStore(ctrl),
		members:   mocks.NewMockMemberStore(ctrl),
		messages:  mocks.NewMockMessageStore(ctrl),
		reactions: mocks.NewMockReactionStore(ctrl),
		tx:        mocks.NewMockTransactor(ctrl),
		calls:     mocks.NewMockCallRoster(ctrl),
		attempts:  1,
	}
	events := mocks.NewMockPublisher(ctrl)
	events.EXPECT().ToUser(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().
		Do(func(_ context.Context, id int64, ev realtime.Event) {
			e.log = append(e.log, published{method: "ToUser", to: []int64{id}, event: ev})
		})
	events.EXPECT().ToUsers(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().
		Do(func(_ context.Context, ids []int64, ev realtime.Event) {
			e.log = append(e.log, published{method: "ToUsers", to: append([]int64(nil), ids...), event: ev})
		})
	presence := mocks.NewMockPresenceNotifier(ctrl)
	presence.EXPECT().ContactsChanged(gomock.Any(), gomock.Any()).AnyTimes().
		Do(func(_ context.Context, ids []int64) {
			e.log = append(e.log, published{method: "ContactsChanged", to: append([]int64(nil), ids...)})
		})
	e.calls.EXPECT().RemoveUser(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().
		Do(func(_ context.Context, chatID, userID int64) {
			e.log = append(e.log, published{method: "RemoveUser", to: []int64{chatID, userID}})
		})
	e.tx.EXPECT().WithinTx(gomock.Any(), gomock.Any()).AnyTimes().
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
			for range e.attempts {
				if err := fn(ctx); err != nil {
					return err
				}
			}
			if e.txErr == nil && e.afterCommit != nil {
				e.afterCommit()
			}
			return e.txErr
		})

	svc, err := chatuc.NewService(chatuc.Deps{
		Chats: e.chats, Members: e.members, Messages: e.messages, Reactions: e.reactions,
		Tx: e.tx, Events: events, Calls: e.calls, Presence: presence,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	return e
}

// view — вид чата для userID (чтобы различать, кому что ушло).
func view(c chat.Chat, userID int64) chat.View {
	return chat.View{Chat: c, MyLastReadMessageID: userID * 1000}
}

// expectViews — GetView для каждого пользователя возвращает его вид.
func (e *env) expectViews(c chat.Chat, users ...int64) {
	for _, u := range users {
		e.chats.EXPECT().GetView(gomock.Any(), c.ID, u).Return(view(c, u), nil)
	}
}

// member — участие (для проверки прав).
func (e *env) member(chatID, userID int64) {
	e.members.EXPECT().Get(gomock.Any(), chatID, userID).Return(chat.Member{ChatID: chatID, UserID: userID}, nil)
}

func (e *env) notMember(chatID, userID int64) {
	e.members.EXPECT().Get(gomock.Any(), chatID, userID).Return(chat.Member{}, chat.ErrNotMember)
}

func wantField(t *testing.T, err error, name string, want error) {
	t.Helper()
	var ve *chat.ValidationError
	if !errors.As(err, &ve) || !errors.Is(ve.Fields[name], want) {
		t.Fatalf("err = %v, want field %s: %v", err, name, want)
	}
}

func wantLog(t *testing.T, got, want []published) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("published:\n got %+v\nwant %+v", got, want)
	}
}

// --- список и сведения ---

func TestListChats_CursorRoundTrip(t *testing.T) {
	e := newEnv(t)
	next := &chat.ListCursor{LastMessageID: 0, CreatedAt: t0.Add(123456 * time.Nanosecond), ChatID: 7}
	e.chats.EXPECT().ListViews(gomock.Any(), anna, (*chat.ListCursor)(nil), chatuc.DefaultPageLimit).
		Return([]chat.View{view(group, anna)}, next, nil)
	page, err := e.svc.ListChats(ctxTest, anna, 0, "")
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	e.chats.EXPECT().ListViews(gomock.Any(), anna, next, 5).Return(nil, nil, nil)
	page, err = e.svc.ListChats(ctxTest, anna, 5, page.NextCursor)
	if err != nil || page.Items == nil || len(page.Items) != 0 || page.NextCursor != "" {
		t.Fatalf("second page = %+v, %v", page, err)
	}
	for _, bad := range []string{"!!!", "eyJrIjoidSIsImkiOjF9" /* курсор пользователей */} {
		if _, err := e.svc.ListChats(ctxTest, anna, 0, bad); !errors.Is(err, chatuc.ErrInvalidCursor) {
			t.Errorf("cursor %q: %v, want ErrInvalidCursor", bad, err)
		}
	}
}

func TestMembers_NotMember(t *testing.T) {
	e := newEnv(t)
	e.members.EXPECT().List(gomock.Any(), chatID).Return([]chat.MemberProfile{{IsOwner: true}}, nil)
	if _, err := e.svc.Members(ctxTest, vera, chatID); !errors.Is(err, chat.ErrChatNotFound) {
		t.Fatalf("err = %v, want ErrChatNotFound", err)
	}
}

// --- личный чат ---

func TestOpenDirect(t *testing.T) {
	t.Run("self", func(t *testing.T) {
		e := newEnv(t)
		_, _, err := e.svc.OpenDirect(ctxTest, anna, anna)
		wantField(t, err, "user_id", field.ErrSelf)
	})
	t.Run("peer not found", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().OpenDirect(gomock.Any(), anna, int64(99)).Return(chat.Chat{}, false, chat.ErrUserNotFound)
		_, _, err := e.svc.OpenDirect(ctxTest, anna, 99)
		wantField(t, err, "user_id", field.ErrNotFound)
	})
	t.Run("created: chat.created only to creator", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().OpenDirect(gomock.Any(), anna, boris).Return(direct, true, nil)
		e.expectViews(direct, anna)
		v, created, err := e.svc.OpenDirect(ctxTest, anna, boris)
		if err != nil || !created || v.Chat.ID != chatID {
			t.Fatalf("OpenDirect = %+v, %v, %v", v, created, err)
		}
		wantLog(t, e.log, []published{{"ToUser", []int64{anna}, chat.ChatCreated{View: view(direct, anna), ViewerID: anna}}})
	})
	t.Run("existing: no events", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().OpenDirect(gomock.Any(), anna, boris).Return(direct, false, nil)
		e.expectViews(direct, anna)
		if _, created, err := e.svc.OpenDirect(ctxTest, anna, boris); err != nil || created {
			t.Fatalf("created = %v, err = %v", created, err)
		}
		wantLog(t, e.log, nil)
	})
}

// --- группа ---

func TestCreateGroup(t *testing.T) {
	t.Run("blank title", func(t *testing.T) {
		e := newEnv(t)
		_, err := e.svc.CreateGroup(ctxTest, anna, "   ", nil)
		wantField(t, err, "title", field.ErrRequired)
	})
	t.Run("unknown member", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().CreateGroup(gomock.Any(), anna, "Друзья", []int64{99}).Return(chat.Chat{}, chat.ErrUserNotFound)
		_, err := e.svc.CreateGroup(ctxTest, anna, "Друзья", []int64{99})
		wantField(t, err, "member_ids", field.ErrNotFound)
		wantLog(t, e.log, nil)
	})
	t.Run("system messages, catch up, chat.created to everyone", func(t *testing.T) {
		e := newEnv(t)
		// Свой id и повторы отбрасываются.
		e.chats.EXPECT().CreateGroup(gomock.Any(), anna, "Друзья", []int64{boris, vera}).Return(group, nil)
		gomock.InOrder(
			e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, chat.SystemEvent{Type: chat.EventGroupCreated}),
			e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna,
				chat.SystemEvent{Type: chat.EventMembersAdded, UserIDs: []int64{boris, vera}}),
			e.members.EXPECT().CatchUp(gomock.Any(), chatID, []int64{anna, boris, vera}),
		)
		e.expectViews(group, anna, boris, vera, anna)
		v, err := e.svc.CreateGroup(ctxTest, anna, " Друзья ", []int64{boris, anna, vera, boris})
		if err != nil || v.Chat.ID != chatID {
			t.Fatalf("CreateGroup = %+v, %v", v, err)
		}
		wantLog(t, e.log, []published{
			{"ToUser", []int64{anna}, chat.ChatCreated{View: view(group, anna), ViewerID: anna}},
			{"ToUser", []int64{boris}, chat.ChatCreated{View: view(group, boris), ViewerID: boris}},
			{"ToUser", []int64{vera}, chat.ChatCreated{View: view(group, vera), ViewerID: vera}},
			{"ContactsChanged", []int64{anna, boris, vera}, nil},
		})
	})
	t.Run("alone: no members_added", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().CreateGroup(gomock.Any(), anna, "Я", []int64{}).Return(group, nil)
		e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, chat.SystemEvent{Type: chat.EventGroupCreated})
		e.members.EXPECT().CatchUp(gomock.Any(), chatID, []int64{anna})
		e.expectViews(group, anna, anna)
		if _, err := e.svc.CreateGroup(ctxTest, anna, "Я", nil); err != nil {
			t.Fatal(err)
		}
		if len(e.log) != 2 || e.log[1].method != "ContactsChanged" {
			t.Errorf("published %+v, want chat.created and ContactsChanged", e.log)
		}
	})
}

// groupRights — общие проверки управляющих действий: не участник — 404,
// личный чат — group_only, не владелец — 403; без событий.
func groupRights(t *testing.T, run func(e *env, actor int64) error) {
	t.Helper()
	t.Run("not a member", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.notMember(chatID, gleb)
		if err := run(e, gleb); !errors.Is(err, chat.ErrChatNotFound) {
			t.Fatalf("err = %v, want ErrChatNotFound", err)
		}
		wantLog(t, e.log, nil)
	})
	t.Run("no chat", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(chat.Chat{}, chat.ErrChatNotFound)
		if err := run(e, anna); !errors.Is(err, chat.ErrChatNotFound) {
			t.Fatalf("err = %v, want ErrChatNotFound", err)
		}
	})
	t.Run("direct chat", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(direct, nil)
		e.member(chatID, anna)
		if err := run(e, anna); !errors.Is(err, chat.ErrGroupOnly) {
			t.Fatalf("err = %v, want ErrGroupOnly", err)
		}
	})
	t.Run("not the owner", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, boris)
		if err := run(e, boris); !errors.Is(err, chatuc.ErrForbidden) {
			t.Fatalf("err = %v, want ErrForbidden", err)
		}
		wantLog(t, e.log, nil)
	})
}

func TestRename(t *testing.T) {
	groupRights(t, func(e *env, actor int64) error {
		_, err := e.svc.Rename(ctxTest, actor, chatID, "Новое")
		return err
	})
	t.Run("too long", func(t *testing.T) {
		e := newEnv(t)
		_, err := e.svc.Rename(ctxTest, anna, chatID, string(make([]rune, 65)))
		var ve *chat.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("same title: nothing", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.expectViews(group, anna)
		if _, err := e.svc.Rename(ctxTest, anna, chatID, "Друзья"); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, nil)
	})
	t.Run("renamed", func(t *testing.T) {
		e := newEnv(t)
		sys := chat.Message{
			ID: 101, ChatID: chatID, AuthorID: anna, Kind: chat.KindSystem,
			System: &chat.SystemEvent{Type: chat.EventGroupRenamed, Title: "Новое"},
		}
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.chats.EXPECT().Rename(gomock.Any(), chatID, "Новое")
		e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, *sys.System).Return(sys, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		e.expectViews(group, anna, boris, anna)
		if _, err := e.svc.Rename(ctxTest, anna, chatID, "Новое"); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, []published{
			{"ToUsers", []int64{anna, boris}, chat.MessageNew{Message: sys}},
			{"ToUser", []int64{anna}, chat.ChatUpdated{View: view(group, anna), ViewerID: anna}},
			{"ToUser", []int64{boris}, chat.ChatUpdated{View: view(group, boris), ViewerID: boris}},
		})
	})
}

func TestAddMembers(t *testing.T) {
	groupRights(t, func(e *env, actor int64) error {
		_, err := e.svc.AddMembers(ctxTest, actor, chatID, []int64{vera})
		return err
	})
	t.Run("unknown user", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().Add(gomock.Any(), chatID, []int64{99}).Return(nil, chat.ErrUserNotFound)
		_, err := e.svc.AddMembers(ctxTest, anna, chatID, []int64{99})
		wantField(t, err, "user_ids", field.ErrNotFound)
	})
	t.Run("everyone already there: no message, no events", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().Add(gomock.Any(), chatID, []int64{boris}).Return([]int64{}, nil)
		e.members.EXPECT().List(gomock.Any(), chatID).Return([]chat.MemberProfile{}, nil)
		if _, err := e.svc.AddMembers(ctxTest, anna, chatID, []int64{boris}); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, nil)
	})
	t.Run("added: newcomers get chat.created only, old members message.new and chat.updated", func(t *testing.T) {
		e := newEnv(t)
		sys := chat.Message{
			ID: 101, ChatID: chatID, AuthorID: anna, Kind: chat.KindSystem,
			System: &chat.SystemEvent{Type: chat.EventMembersAdded, UserIDs: []int64{vera, gleb}},
		}
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().Add(gomock.Any(), chatID, []int64{vera, boris, gleb}).Return([]int64{vera, gleb}, nil)
		gomock.InOrder(
			e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, *sys.System).Return(sys, nil),
			e.members.EXPECT().CatchUp(gomock.Any(), chatID, []int64{vera, gleb}),
		)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris, vera, gleb}, nil)
		e.members.EXPECT().List(gomock.Any(), chatID).Return([]chat.MemberProfile{{}, {}, {}, {}}, nil)
		e.expectViews(group, vera, gleb, anna, boris)
		list, err := e.svc.AddMembers(ctxTest, anna, chatID, []int64{vera, boris, gleb})
		if err != nil || len(list) != 4 {
			t.Fatalf("AddMembers = %d, %v", len(list), err)
		}
		wantLog(t, e.log, []published{
			{"ToUser", []int64{vera}, chat.ChatCreated{View: view(group, vera), ViewerID: vera}},
			{"ToUser", []int64{gleb}, chat.ChatCreated{View: view(group, gleb), ViewerID: gleb}},
			{"ToUsers", []int64{anna, boris}, chat.MessageNew{Message: sys}},
			{"ToUser", []int64{anna}, chat.ChatUpdated{View: view(group, anna), ViewerID: anna}},
			{"ToUser", []int64{boris}, chat.ChatUpdated{View: view(group, boris), ViewerID: boris}},
			{"ContactsChanged", []int64{anna, boris, vera, gleb}, nil},
		})
	})
}

func TestRemoveMember(t *testing.T) {
	groupRights(t, func(e *env, actor int64) error {
		return e.svc.RemoveMember(ctxTest, actor, chatID, vera)
	})
	t.Run("owner with other members cannot leave", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().Remove(gomock.Any(), chatID, anna).Return(false, chat.ErrOwnerMustTransfer)
		if err := e.svc.RemoveMember(ctxTest, anna, chatID, anna); !errors.Is(err, chat.ErrOwnerMustTransfer) {
			t.Fatalf("err = %v, want ErrOwnerMustTransfer", err)
		}
		wantLog(t, e.log, nil)
	})
	t.Run("sole owner leaves: group deleted, no system message", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().Remove(gomock.Any(), chatID, anna).Return(true, nil)
		// InsertSystem, IDs и GetView не ожидаются: мок упадёт на лишнем вызове.
		if err := e.svc.RemoveMember(ctxTest, anna, chatID, anna); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, []published{
			{"ToUser", []int64{anna}, chat.ChatRemoved{ChatID: chatID}},
			{"RemoveUser", []int64{chatID, anna}, nil},
			{"ContactsChanged", []int64{anna}, nil},
		})
	})
	t.Run("target not a member", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().Remove(gomock.Any(), chatID, gleb).Return(false, chat.ErrNotMember)
		if err := e.svc.RemoveMember(ctxTest, anna, chatID, gleb); !errors.Is(err, chat.ErrChatNotFound) {
			t.Fatalf("err = %v, want ErrChatNotFound", err)
		}
		wantLog(t, e.log, nil)
	})
	t.Run("removed by owner", func(t *testing.T) {
		e := newEnv(t)
		sys := chat.Message{
			ID: 101, ChatID: chatID, AuthorID: anna, Kind: chat.KindSystem,
			System: &chat.SystemEvent{Type: chat.EventMemberRemoved, UserID: vera},
		}
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().Remove(gomock.Any(), chatID, vera)
		e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, *sys.System).Return(sys, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		e.expectViews(group, anna, boris)
		if err := e.svc.RemoveMember(ctxTest, anna, chatID, vera); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, []published{
			{"ToUser", []int64{vera}, chat.ChatRemoved{ChatID: chatID}},
			{"ToUsers", []int64{anna, boris}, chat.MessageNew{Message: sys}},
			{"ToUser", []int64{anna}, chat.ChatUpdated{View: view(group, anna), ViewerID: anna}},
			{"ToUser", []int64{boris}, chat.ChatUpdated{View: view(group, boris), ViewerID: boris}},
			{"RemoveUser", []int64{chatID, vera}, nil},
			{"ContactsChanged", []int64{vera, anna, boris}, nil},
		})
	})
	t.Run("member leaves", func(t *testing.T) {
		e := newEnv(t)
		sys := chat.Message{
			ID: 101, ChatID: chatID, AuthorID: boris, Kind: chat.KindSystem,
			System: &chat.SystemEvent{Type: chat.EventMemberLeft},
		}
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, boris)
		e.members.EXPECT().Remove(gomock.Any(), chatID, boris)
		e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, boris, *sys.System).Return(sys, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna}, nil)
		e.expectViews(group, anna)
		if err := e.svc.RemoveMember(ctxTest, boris, chatID, boris); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, []published{
			{"ToUser", []int64{boris}, chat.ChatRemoved{ChatID: chatID}},
			{"ToUser", []int64{anna}, chat.MessageNew{Message: sys}},
			{"ToUser", []int64{anna}, chat.ChatUpdated{View: view(group, anna), ViewerID: anna}},
			{"RemoveUser", []int64{chatID, boris}, nil},
			{"ContactsChanged", []int64{boris, anna}, nil},
		})
	})
	t.Run("transaction fails: nothing published, nobody removed from call", func(t *testing.T) {
		e := newEnv(t)
		e.txErr = errDB
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().Remove(gomock.Any(), chatID, vera)
		e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, gomock.Any()).Return(chat.Message{ID: 101}, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		if err := e.svc.RemoveMember(ctxTest, anna, chatID, vera); !errors.Is(err, errDB) {
			t.Fatalf("err = %v, want errDB", err)
		}
		wantLog(t, e.log, nil)
	})
}

func TestTransferOwnership(t *testing.T) {
	groupRights(t, func(e *env, actor int64) error {
		_, err := e.svc.TransferOwnership(ctxTest, actor, chatID, vera)
		return err
	})
	t.Run("to a non-member", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().TransferOwnership(gomock.Any(), chatID, gleb).Return(chat.ErrNotMember)
		_, err := e.svc.TransferOwnership(ctxTest, anna, chatID, gleb)
		wantField(t, err, "user_id", field.ErrNotMember)
	})
	t.Run("to oneself", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		_, err := e.svc.TransferOwnership(ctxTest, anna, chatID, anna)
		wantField(t, err, "user_id", field.ErrSelf)
	})
	t.Run("transferred", func(t *testing.T) {
		e := newEnv(t)
		sys := chat.Message{
			ID: 101, ChatID: chatID, AuthorID: anna, Kind: chat.KindSystem,
			System: &chat.SystemEvent{Type: chat.EventOwnerChanged, UserID: boris},
		}
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.members.EXPECT().TransferOwnership(gomock.Any(), chatID, boris)
		e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, *sys.System).Return(sys, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		e.expectViews(group, anna, boris, anna)
		if _, err := e.svc.TransferOwnership(ctxTest, anna, chatID, boris); err != nil {
			t.Fatal(err)
		}
		if len(e.log) != 3 || !reflect.DeepEqual(e.log[0].event, chat.MessageNew{Message: sys}) {
			t.Errorf("published %+v", e.log)
		}
	})
}

// --- история ---

func TestHistory(t *testing.T) {
	one, two := int64(1), int64(2)
	t.Run("cursors are exclusive", func(t *testing.T) {
		e := newEnv(t)
		if _, err := e.svc.History(ctxTest, anna, chatID, chat.HistoryQuery{Before: &two, Around: &one}); !errors.Is(err, chatuc.ErrCursorConflict) {
			t.Fatalf("err = %v, want ErrCursorConflict", err)
		}
	})
	t.Run("not a member", func(t *testing.T) {
		e := newEnv(t)
		e.notMember(chatID, gleb)
		if _, err := e.svc.History(ctxTest, gleb, chatID, chat.HistoryQuery{}); !errors.Is(err, chat.ErrChatNotFound) {
			t.Fatalf("err = %v, want ErrChatNotFound", err)
		}
	})
	t.Run("page", func(t *testing.T) {
		e := newEnv(t)
		e.member(chatID, anna)
		q := chat.HistoryQuery{After: &one, Limit: 20}
		e.messages.EXPECT().History(gomock.Any(), chatID, q).Return(chat.HistoryPage{HasMoreBefore: true}, nil)
		page, err := e.svc.History(ctxTest, anna, chatID, q)
		if err != nil || page.Items == nil || !page.HasMoreBefore {
			t.Fatalf("History = %+v, %v", page, err)
		}
	})
}

// --- отправка ---

var clientID = chat.ClientID{1, 2, 3}

func textMsg(id int64) chat.Message {
	return chat.Message{ID: id, ChatID: chatID, AuthorID: anna, Kind: chat.KindText, Text: "Привет", ClientID: clientID, CreatedAt: t0}
}

func TestSend_Validation(t *testing.T) {
	e := newEnv(t)
	_, _, err := e.svc.Send(ctxTest, anna, chatuc.SendInput{ChatID: chatID, Text: " \n "})
	wantField(t, err, "text", field.ErrRequired)
}

func TestSend_NotMember(t *testing.T) {
	e := newEnv(t)
	e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
	e.notMember(chatID, gleb)
	if _, _, err := e.svc.Send(ctxTest, gleb, chatuc.SendInput{ChatID: chatID, Text: "x"}); !errors.Is(err, chat.ErrChatNotFound) {
		t.Fatalf("err = %v, want ErrChatNotFound", err)
	}
	wantLog(t, e.log, nil)
}

func TestSend_ReplyNotFound(t *testing.T) {
	e := newEnv(t)
	e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
	e.member(chatID, anna)
	e.messages.EXPECT().InsertText(gomock.Any(), gomock.Any()).Return(chat.Message{}, false, chat.ErrReplyNotFound)
	_, _, err := e.svc.Send(ctxTest, anna, chatuc.SendInput{ChatID: chatID, Text: "x", ReplyToID: 5})
	wantField(t, err, "reply_to_id", field.ErrNotFound)
}

func TestSend_FirstMessageRevealsDirectChat(t *testing.T) {
	e := newEnv(t)
	e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(direct, nil)
	e.member(chatID, anna)
	msg := textMsg(101)
	e.messages.EXPECT().InsertText(gomock.Any(), chat.NewText{
		ChatID: chatID, AuthorID: anna, Text: "Привет", ClientID: clientID,
	}).Return(msg, true, nil)
	e.members.EXPECT().AdvanceRead(gomock.Any(), chatID, anna, int64(101)).Return(true, nil)
	e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
	revealed := direct
	revealed.LastMessageID = 101
	e.chats.EXPECT().GetView(gomock.Any(), chatID, boris).Return(view(revealed, boris), nil)

	got, created, err := e.svc.Send(ctxTest, anna, chatuc.SendInput{ChatID: chatID, Text: "  Привет ", ClientID: clientID})
	if err != nil || !created || got.ID != 101 {
		t.Fatalf("Send = %+v, %v, %v", got, created, err)
	}
	wantLog(t, e.log, []published{
		{"ToUser", []int64{boris}, chat.ChatCreated{View: view(revealed, boris), ViewerID: boris}},
		{"ToUsers", []int64{anna, boris}, chat.MessageNew{Message: msg}},
		{"ToUsers", []int64{anna, boris}, chat.ChatRead{ChatID: chatID, UserID: anna, LastReadMessageID: 101}},
		// Первое сообщение в личном чате открывает статусы друг друга.
		{"ContactsChanged", []int64{anna, boris}, nil},
	})
}

func TestSend_PointerNotAdvanced(t *testing.T) {
	e := newEnv(t)
	e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
	e.member(chatID, anna)
	msg := textMsg(101)
	e.messages.EXPECT().InsertText(gomock.Any(), gomock.Any()).Return(msg, true, nil)
	e.members.EXPECT().AdvanceRead(gomock.Any(), chatID, anna, int64(101)).Return(false, nil)
	e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris, vera}, nil)
	if _, _, err := e.svc.Send(ctxTest, anna, chatuc.SendInput{ChatID: chatID, Text: "Привет", ClientID: clientID}); err != nil {
		t.Fatal(err)
	}
	wantLog(t, e.log, []published{{"ToUsers", []int64{anna, boris, vera}, chat.MessageNew{Message: msg}}})
}

func TestSend_Idempotent(t *testing.T) {
	t.Run("same content: 200 without events and pointer move", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.messages.EXPECT().InsertText(gomock.Any(), gomock.Any()).Return(textMsg(101), false, nil)
		// AdvanceRead и IDs не ожидаются: gomock упадёт при вызове.
		got, created, err := e.svc.Send(ctxTest, anna, chatuc.SendInput{ChatID: chatID, Text: "Привет", ClientID: clientID})
		if err != nil || created || got.ID != 101 {
			t.Fatalf("Send = %+v, %v, %v", got, created, err)
		}
		wantLog(t, e.log, nil)
	})
	for name, in := range map[string]chatuc.SendInput{
		"other text":  {ChatID: chatID, Text: "Пока", ClientID: clientID},
		"other reply": {ChatID: chatID, Text: "Привет", ReplyToID: 7, ClientID: clientID},
	} {
		t.Run(name+": conflict", func(t *testing.T) {
			e := newEnv(t)
			e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
			e.member(chatID, anna)
			e.messages.EXPECT().InsertText(gomock.Any(), gomock.Any()).Return(textMsg(101), false, nil)
			if _, _, err := e.svc.Send(ctxTest, anna, in); !errors.Is(err, chat.ErrIdempotencyConflict) {
				t.Fatalf("err = %v, want ErrIdempotencyConflict", err)
			}
			wantLog(t, e.log, nil)
		})
	}
	t.Run("other chat: conflict from the store", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.member(chatID, anna)
		e.messages.EXPECT().InsertText(gomock.Any(), gomock.Any()).Return(chat.Message{}, false, chat.ErrIdempotencyConflict)
		if _, _, err := e.svc.Send(ctxTest, anna, chatuc.SendInput{ChatID: chatID, Text: "Привет", ClientID: clientID}); !errors.Is(err, chat.ErrIdempotencyConflict) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestSend_TxRetryPublishesOnce(t *testing.T) {
	e := newEnv(t)
	e.attempts = 2
	e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil).Times(2)
	e.members.EXPECT().Get(gomock.Any(), chatID, anna).Return(chat.Member{}, nil).Times(2)
	msg := textMsg(101)
	e.messages.EXPECT().InsertText(gomock.Any(), gomock.Any()).Return(msg, true, nil).Times(2)
	e.members.EXPECT().AdvanceRead(gomock.Any(), chatID, anna, int64(101)).Return(true, nil).Times(2)
	e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil).Times(2)
	if _, _, err := e.svc.Send(ctxTest, anna, chatuc.SendInput{ChatID: chatID, Text: "Привет", ClientID: clientID}); err != nil {
		t.Fatal(err)
	}
	wantLog(t, e.log, []published{
		{"ToUsers", []int64{anna, boris}, chat.MessageNew{Message: msg}},
		{"ToUsers", []int64{anna, boris}, chat.ChatRead{ChatID: chatID, UserID: anna, LastReadMessageID: 101}},
	})
}

func TestSend_TxFailsPublishesNothing(t *testing.T) {
	e := newEnv(t)
	e.txErr = errDB
	e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(direct, nil)
	e.member(chatID, anna)
	e.messages.EXPECT().InsertText(gomock.Any(), gomock.Any()).Return(textMsg(101), true, nil)
	e.members.EXPECT().AdvanceRead(gomock.Any(), chatID, anna, int64(101)).Return(true, nil)
	e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
	if _, _, err := e.svc.Send(ctxTest, anna, chatuc.SendInput{ChatID: chatID, Text: "Привет"}); !errors.Is(err, errDB) {
		t.Fatalf("err = %v, want errDB", err)
	}
	wantLog(t, e.log, nil)
}

// --- прочтение ---

func TestMarkRead(t *testing.T) {
	t.Run("advanced: chat.read to members", func(t *testing.T) {
		e := newEnv(t)
		e.members.EXPECT().AdvanceRead(gomock.Any(), chatID, boris, int64(150)).Return(true, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		if err := e.svc.MarkRead(ctxTest, boris, chatID, 150); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, []published{{"ToUsers", []int64{anna, boris}, chat.ChatRead{ChatID: chatID, UserID: boris, LastReadMessageID: 150}}})
	})
	t.Run("not advanced: nothing", func(t *testing.T) {
		e := newEnv(t)
		e.members.EXPECT().AdvanceRead(gomock.Any(), chatID, boris, int64(50)).Return(false, nil)
		if err := e.svc.MarkRead(ctxTest, boris, chatID, 50); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, nil)
	})
	t.Run("not a member", func(t *testing.T) {
		e := newEnv(t)
		e.members.EXPECT().AdvanceRead(gomock.Any(), chatID, gleb, int64(50)).Return(false, chat.ErrNotMember)
		if err := e.svc.MarkRead(ctxTest, gleb, chatID, 50); !errors.Is(err, chat.ErrChatNotFound) {
			t.Fatalf("err = %v, want ErrChatNotFound", err)
		}
	})
	t.Run("message from another chat", func(t *testing.T) {
		e := newEnv(t)
		e.members.EXPECT().AdvanceRead(gomock.Any(), chatID, boris, int64(5)).Return(false, chat.ErrMessageNotFound)
		wantField(t, e.svc.MarkRead(ctxTest, boris, chatID, 5), "message_id", field.ErrNotFound)
	})
}

// --- реакции ---

func TestSetReaction(t *testing.T) {
	msg := textMsg(101)
	groups := []chat.ReactionGroup{{Emoji: chat.EmojiFire, UserIDs: []int64{boris}}}

	t.Run("emoji not from the set", func(t *testing.T) {
		e := newEnv(t)
		_, err := e.svc.SetReaction(ctxTest, boris, 101, "👎")
		wantField(t, err, "emoji", field.ErrInvalid)
	})
	t.Run("no message", func(t *testing.T) {
		e := newEnv(t)
		e.messages.EXPECT().GetForUpdate(gomock.Any(), int64(101)).Return(chat.Message{}, chat.ErrMessageNotFound)
		if _, err := e.svc.SetReaction(ctxTest, boris, 101, chat.EmojiFire); !errors.Is(err, chat.ErrMessageNotFound) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("not a member of its chat", func(t *testing.T) {
		e := newEnv(t)
		e.messages.EXPECT().GetForUpdate(gomock.Any(), int64(101)).Return(msg, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		if _, err := e.svc.SetReaction(ctxTest, gleb, 101, chat.EmojiFire); !errors.Is(err, chat.ErrMessageNotFound) {
			t.Fatalf("err = %v, want ErrMessageNotFound", err)
		}
	})
	t.Run("system message", func(t *testing.T) {
		e := newEnv(t)
		sys := chat.Message{ID: 101, ChatID: chatID, Kind: chat.KindSystem, System: &chat.SystemEvent{Type: chat.EventGroupCreated}}
		e.messages.EXPECT().GetForUpdate(gomock.Any(), int64(101)).Return(sys, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		if _, err := e.svc.SetReaction(ctxTest, boris, 101, chat.EmojiFire); !errors.Is(err, chatuc.ErrMessageIsSystem) {
			t.Fatalf("err = %v, want ErrMessageIsSystem", err)
		}
	})
	t.Run("set: message.reaction to each member with own viewer", func(t *testing.T) {
		e := newEnv(t)
		e.messages.EXPECT().GetForUpdate(gomock.Any(), int64(101)).Return(msg, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		e.reactions.EXPECT().Set(gomock.Any(), int64(101), boris, chat.EmojiFire).Return(true, nil)
		e.reactions.EXPECT().ListByMessage(gomock.Any(), int64(101)).Return(groups, nil)
		res, err := e.svc.SetReaction(ctxTest, boris, 101, chat.EmojiFire)
		if err != nil || res.ChatID != chatID || !reflect.DeepEqual(res.Reactions, groups) {
			t.Fatalf("SetReaction = %+v, %v", res, err)
		}
		wantLog(t, e.log, []published{
			{"ToUser", []int64{anna}, chat.MessageReaction{ChatID: chatID, MessageID: 101, Reactions: groups, ViewerID: anna}},
			{"ToUser", []int64{boris}, chat.MessageReaction{ChatID: chatID, MessageID: 101, Reactions: groups, ViewerID: boris}},
		})
	})
	t.Run("same reaction again: no events", func(t *testing.T) {
		e := newEnv(t)
		e.messages.EXPECT().GetForUpdate(gomock.Any(), int64(101)).Return(msg, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		e.reactions.EXPECT().Set(gomock.Any(), int64(101), boris, chat.EmojiFire).Return(false, nil)
		e.reactions.EXPECT().ListByMessage(gomock.Any(), int64(101)).Return(groups, nil)
		if _, err := e.svc.SetReaction(ctxTest, boris, 101, chat.EmojiFire); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, nil)
	})
}

func TestRemoveReaction(t *testing.T) {
	msg := textMsg(101)
	t.Run("nothing to remove: current reactions, no events", func(t *testing.T) {
		e := newEnv(t)
		e.messages.EXPECT().GetForUpdate(gomock.Any(), int64(101)).Return(msg, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		e.reactions.EXPECT().Remove(gomock.Any(), int64(101), boris).Return(false, nil)
		e.reactions.EXPECT().ListByMessage(gomock.Any(), int64(101)).Return(nil, nil)
		res, err := e.svc.RemoveReaction(ctxTest, boris, 101)
		if err != nil || res.Reactions == nil {
			t.Fatalf("RemoveReaction = %+v, %v", res, err)
		}
		wantLog(t, e.log, nil)
	})
	t.Run("removed: events", func(t *testing.T) {
		e := newEnv(t)
		e.messages.EXPECT().GetForUpdate(gomock.Any(), int64(101)).Return(msg, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		e.reactions.EXPECT().Remove(gomock.Any(), int64(101), boris).Return(true, nil)
		e.reactions.EXPECT().ListByMessage(gomock.Any(), int64(101)).Return([]chat.ReactionGroup{}, nil)
		if _, err := e.svc.RemoveReaction(ctxTest, boris, 101); err != nil {
			t.Fatal(err)
		}
		if len(e.log) != 2 {
			t.Errorf("published %+v, want two message.reaction", e.log)
		}
	})
}

// --- вид чата после фиксации ---

func TestFlush_ViewErrorSkipsOnlyThatRecipient(t *testing.T) {
	e := newEnv(t)
	e.chats.EXPECT().CreateGroup(gomock.Any(), anna, "Друзья", []int64{boris}).Return(group, nil)
	e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, gomock.Any()).Times(2)
	e.members.EXPECT().CatchUp(gomock.Any(), chatID, []int64{anna, boris})
	// Первый вызов — ответ создателю внутри транзакции, второй — его
	// chat.created после фиксации.
	gomock.InOrder(
		e.chats.EXPECT().GetView(gomock.Any(), chatID, anna).Return(view(group, anna), nil),
		e.chats.EXPECT().GetView(gomock.Any(), chatID, anna).Return(chat.View{}, errDB),
	)
	e.chats.EXPECT().GetView(gomock.Any(), chatID, boris).Return(view(group, boris), nil)
	if _, err := e.svc.CreateGroup(ctxTest, anna, "Друзья", []int64{boris}); err != nil {
		t.Fatal(err)
	}
	wantLog(t, e.log, []published{
		{"ToUser", []int64{boris}, chat.ChatCreated{View: view(group, boris), ViewerID: boris}},
		{"ContactsChanged", []int64{anna, boris}, nil},
	})
}

// Клиент оборвал запрос сразу после фиксации: рассылка идёт на контексте без
// отмены, вид чата читается и события уходят.
func TestFlush_SurvivesCancelledRequest(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(ctxTest)
	defer cancel()
	e.afterCommit = cancel
	sys := chat.Message{
		ID: 101, ChatID: chatID, AuthorID: anna, Kind: chat.KindSystem,
		System: &chat.SystemEvent{Type: chat.EventMemberRemoved, UserID: vera},
	}
	e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
	e.member(chatID, anna)
	e.members.EXPECT().Remove(gomock.Any(), chatID, vera)
	e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, gomock.Any()).Return(sys, nil)
	e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
	e.chats.EXPECT().GetView(gomock.Any(), chatID, gomock.Any()).Times(2).
		DoAndReturn(func(ctx context.Context, _, userID int64) (chat.View, error) {
			if err := ctx.Err(); err != nil {
				return chat.View{}, err
			}
			return view(group, userID), nil
		})
	if err := e.svc.RemoveMember(ctx, anna, chatID, vera); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("request context must be cancelled by now")
	}
	wantLog(t, e.log, []published{
		{"ToUser", []int64{vera}, chat.ChatRemoved{ChatID: chatID}},
		{"ToUsers", []int64{anna, boris}, chat.MessageNew{Message: sys}},
		{"ToUser", []int64{anna}, chat.ChatUpdated{View: view(group, anna), ViewerID: anna}},
		{"ToUser", []int64{boris}, chat.ChatUpdated{View: view(group, boris), ViewerID: boris}},
		{"RemoveUser", []int64{chatID, vera}, nil},
		{"ContactsChanged", []int64{vera, anna, boris}, nil},
	})
}

func TestMarkRead_SurvivesCancelledRequest(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(ctxTest)
	e.members.EXPECT().AdvanceRead(gomock.Any(), chatID, boris, int64(150)).
		DoAndReturn(func(context.Context, int64, int64, int64) (bool, error) {
			cancel() // указатель сдвинут, клиент ушёл
			return true, nil
		})
	e.members.EXPECT().IDs(gomock.Any(), chatID).
		DoAndReturn(func(ctx context.Context, _ int64) ([]int64, error) {
			return []int64{anna, boris}, ctx.Err()
		})
	if err := e.svc.MarkRead(ctx, boris, chatID, 150); err != nil {
		t.Fatal(err)
	}
	if len(e.log) != 1 {
		t.Errorf("published %+v, want chat.read", e.log)
	}
}

func TestNewService_RequiresDeps(t *testing.T) {
	if _, err := chatuc.NewService(chatuc.Deps{}); err == nil {
		t.Error("NewService without deps must fail")
	}
}
