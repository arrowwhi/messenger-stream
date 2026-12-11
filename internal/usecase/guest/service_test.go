package guest_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"regexp"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
	"github.com/arrowwhi/messenger-stream/internal/usecase/guest/mocks"
)

var (
	now     = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	ctxTest = context.Background()
	errDB   = errors.New("db is down")
	callA   = call.ID{0xa}

	tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
)

const (
	chatID    int64 = 10
	annaID    int64 = 1
	borisID   int64 = 2
	linkToken       = "Z3Vlc3RMaW5rVG9rZW4x"
)

type env struct {
	svc      *guest.Service
	sessions *guest.Sessions
	rooms    *mocks.MockGuestRooms
	tokens   *mocks.MockGuestTokenStore
	chats    *mocks.MockChatReader
	members  *mocks.MockMemberReader
	events   *mocks.MockPublisher
	clock    *time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctrl := gomock.NewController(t)
	clock := now
	e := &env{
		rooms:   mocks.NewMockGuestRooms(ctrl),
		tokens:  mocks.NewMockGuestTokenStore(ctrl),
		chats:   mocks.NewMockChatReader(ctrl),
		members: mocks.NewMockMemberReader(ctrl),
		events:  mocks.NewMockPublisher(ctrl),
		clock:   &clock,
	}
	nowFn := func() time.Time { return *e.clock }
	svc, err := guest.NewService(guest.Deps{
		Rooms: e.rooms, Tokens: e.tokens, Chats: e.chats, Members: e.members, Events: e.events,
		PublicURL: "https://stream.local/", Now: nowFn,
	})
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := guest.NewSessions(guest.SessionsDeps{Rooms: e.rooms, Tokens: e.tokens, Now: nowFn})
	if err != nil {
		t.Fatal(err)
	}
	e.svc, e.sessions = svc, sessions
	return e
}

func (e *env) member(userID int64, err error) {
	e.members.EXPECT().Get(gomock.Any(), chatID, userID).Return(chat.Member{ChatID: chatID, UserID: userID}, err)
}

// groupRoom — активная групповая комната: Анна (conn a), Борис (переподключается,
// без соединения) и гость (conn g); link — ссылка или nil.
func groupRoom(link *call.GuestLink) call.Snapshot {
	return call.Snapshot{
		ID: callA, ChatID: chatID, Kind: call.KindGroup, State: call.StateActive, Title: "Друзья", StartedAt: now,
		Peers: []call.Peer{
			{ID: "anna-peer-00000001", ConnID: "a", UserID: annaID, Name: "Анна"},
			{ID: "boris-peer-0000001", UserID: borisID, Name: "Борис", Reconnecting: true},
			{ID: "guest-peer-0000001", ConnID: "g", IsGuest: true, Name: "Катя"},
		},
		GuestLink: link,
	}
}

func TestNewServiceRequiresDeps(t *testing.T) {
	if _, err := guest.NewService(guest.Deps{}); err == nil {
		t.Error("NewService without deps must fail")
	}
	ctrl := gomock.NewController(t)
	for _, url := range []string{"", "/", "stream.local", "ftp://stream.local"} {
		_, err := guest.NewService(guest.Deps{
			Rooms: mocks.NewMockGuestRooms(ctrl), Tokens: mocks.NewMockGuestTokenStore(ctrl),
			Chats: mocks.NewMockChatReader(ctrl), Members: mocks.NewMockMemberReader(ctrl),
			Events: mocks.NewMockPublisher(ctrl), PublicURL: url,
		})
		if err == nil {
			t.Errorf("NewService with public url %q must fail", url)
		}
	}
	if _, err := guest.NewSessions(guest.SessionsDeps{}); err == nil {
		t.Error("NewSessions without deps must fail")
	}
}

func TestGetLink(t *testing.T) {
	e := newEnv(t)
	link := &call.GuestLink{Token: linkToken, CallID: callA}

	e.member(annaID, nil)
	e.rooms.EXPECT().SnapshotByChat(chatID).Return(groupRoom(link), true)
	got, err := e.svc.GetLink(ctxTest, chatID, annaID)
	if err != nil || got.Token != linkToken || got.URL != "https://stream.local/g/"+linkToken {
		t.Fatalf("GetLink = %+v, %v", got, err)
	}

	// Не участник чата — ошибка участия как есть (404 в транспорте).
	e.member(annaID, chat.ErrNotMember)
	if _, err := e.svc.GetLink(ctxTest, chatID, annaID); !errors.Is(err, chat.ErrNotMember) {
		t.Errorf("not member: %v", err)
	}
	// Звонка нет — не в звонке.
	e.member(annaID, nil)
	e.rooms.EXPECT().SnapshotByChat(chatID).Return(call.Snapshot{}, false)
	if _, err := e.svc.GetLink(ctxTest, chatID, annaID); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("no call: %v", err)
	}
	// Участник чата, но не в звонке.
	e.member(3, nil)
	e.rooms.EXPECT().SnapshotByChat(chatID).Return(groupRoom(link), true)
	if _, err := e.svc.GetLink(ctxTest, chatID, 3); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("not in call: %v", err)
	}
	// Ссылки нет.
	e.member(borisID, nil)
	e.rooms.EXPECT().SnapshotByChat(chatID).Return(groupRoom(nil), true)
	if _, err := e.svc.GetLink(ctxTest, chatID, borisID); !errors.Is(err, guest.ErrLinkNotFound) {
		t.Errorf("no link: %v", err)
	}
}

func TestCreateLinkPublishesToUsersOnly(t *testing.T) {
	e := newEnv(t)
	e.member(annaID, nil)
	var stored call.GuestLink
	e.rooms.EXPECT().CreateGuestLink(chatID, annaID, gomock.Any()).
		DoAndReturn(func(_, _ int64, l call.GuestLink) (call.Snapshot, bool, error) {
			stored = l
			l.CallID = callA
			return groupRoom(&l), true, nil
		})
	e.rooms.EXPECT().Snapshot(callA).DoAndReturn(func(call.ID) (call.Snapshot, bool) {
		l := stored
		l.CallID = callA
		return groupRoom(&l), true
	})
	e.events.EXPECT().ToConns(gomock.Any(), []realtime.ConnID{"a"}, gomock.Any()).
		Do(func(_ context.Context, _ []realtime.ConnID, ev realtime.Event) {
			changed, ok := ev.(call.GuestLinkChanged)
			if !ok || changed.CallID != callA || changed.Link == nil || changed.Link.Token != stored.Token ||
				changed.BaseURL != "https://stream.local" {
				t.Errorf("event = %#v", ev)
			}
		})

	got, created, err := e.svc.CreateLink(ctxTest, chatID, annaID)
	if err != nil || !created {
		t.Fatalf("CreateLink: created %v, err %v", created, err)
	}
	if !tokenPattern.MatchString(stored.Token) || stored.CreatedBy != annaID || !stored.CreatedAt.Equal(now) {
		t.Errorf("stored link = %+v", stored)
	}
	if got.Token != stored.Token || got.URL != "https://stream.local/g/"+stored.Token {
		t.Errorf("link = %+v", got)
	}
}

func TestCreateLinkExistingDoesNotPublish(t *testing.T) {
	e := newEnv(t)
	existing := &call.GuestLink{Token: linkToken, CallID: callA}
	e.member(annaID, nil)
	e.rooms.EXPECT().CreateGuestLink(chatID, annaID, gomock.Any()).Return(groupRoom(existing), false, nil)
	got, created, err := e.svc.CreateLink(ctxTest, chatID, annaID)
	if err != nil || created || got.Token != linkToken {
		t.Fatalf("CreateLink = %+v, %v, %v", got, created, err)
	}
}

func TestCreateLinkErrors(t *testing.T) {
	for _, storeErr := range []error{call.ErrNotInCall, call.ErrGroupOnly, call.ErrCallNotActive} {
		e := newEnv(t)
		e.member(annaID, nil)
		e.rooms.EXPECT().CreateGuestLink(chatID, annaID, gomock.Any()).Return(call.Snapshot{}, false, storeErr)
		if _, _, err := e.svc.CreateLink(ctxTest, chatID, annaID); !errors.Is(err, storeErr) {
			t.Errorf("store error %v: got %v", storeErr, err)
		}
	}

	e := newEnv(t)
	e.member(annaID, chat.ErrChatNotFound)
	if _, _, err := e.svc.CreateLink(ctxTest, chatID, annaID); !errors.Is(err, chat.ErrChatNotFound) {
		t.Errorf("no chat: %v", err)
	}

	// Сбой источника случайности — без обращения к хранилищу.
	ctrl := gomock.NewController(t)
	members := mocks.NewMockMemberReader(ctrl)
	members.EXPECT().Get(gomock.Any(), chatID, annaID).Return(chat.Member{}, nil)
	svc, err := guest.NewService(guest.Deps{
		Rooms: mocks.NewMockGuestRooms(ctrl), Tokens: mocks.NewMockGuestTokenStore(ctrl),
		Chats: mocks.NewMockChatReader(ctrl), Members: members, Events: mocks.NewMockPublisher(ctrl),
		PublicURL: "http://localhost:8080", Random: iotest.ErrReader(errDB),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.CreateLink(ctxTest, chatID, annaID); !errors.Is(err, errDB) {
		t.Errorf("random failure: %v", err)
	}
}

func TestRevokeLink(t *testing.T) {
	e := newEnv(t)
	e.member(borisID, nil)
	e.rooms.EXPECT().RevokeGuestLink(chatID, borisID).Return(groupRoom(nil), true, nil)
	e.rooms.EXPECT().Snapshot(callA).Return(groupRoom(nil), true)
	e.events.EXPECT().ToConns(gomock.Any(), []realtime.ConnID{"a"}, call.GuestLinkChanged{CallID: callA, BaseURL: "https://stream.local"})
	if err := e.svc.RevokeLink(ctxTest, chatID, borisID); err != nil {
		t.Fatal(err)
	}

	// Ссылки не было — без события.
	e.member(borisID, nil)
	e.rooms.EXPECT().RevokeGuestLink(chatID, borisID).Return(groupRoom(nil), false, nil)
	if err := e.svc.RevokeLink(ctxTest, chatID, borisID); err != nil {
		t.Fatal(err)
	}

	e.member(borisID, nil)
	e.rooms.EXPECT().RevokeGuestLink(chatID, borisID).Return(call.Snapshot{}, false, call.ErrNotInCall)
	if err := e.svc.RevokeLink(ctxTest, chatID, borisID); !errors.Is(err, call.ErrNotInCall) {
		t.Errorf("not in call: %v", err)
	}
	e.member(borisID, chat.ErrNotMember)
	if err := e.svc.RevokeLink(ctxTest, chatID, borisID); !errors.Is(err, chat.ErrNotMember) {
		t.Errorf("not member: %v", err)
	}
}

func TestPreview(t *testing.T) {
	e := newEnv(t)
	link := &call.GuestLink{Token: linkToken, CallID: callA}
	e.rooms.EXPECT().SnapshotByGuestLink(linkToken).Return(groupRoom(link), true)
	e.chats.EXPECT().Get(gomock.Any(), chatID).Return(chat.Chat{ID: chatID, Type: chat.TypeGroup, Title: "Поход"}, nil)
	p, err := e.svc.Preview(ctxTest, linkToken)
	if err != nil || p.ChatTitle != "Поход" || len(p.Participants) != 3 || !p.Participants[2].IsGuest {
		t.Fatalf("Preview = %+v, %v", p, err)
	}

	// Нет ссылки, кривой токен — без обращения к чату.
	e.rooms.EXPECT().SnapshotByGuestLink(linkToken).Return(call.Snapshot{}, false)
	for _, tok := range []string{linkToken, "short", strings.Repeat("a", 65), "bad token with spaces", "Z3Vlc3RMaW5rVG9rZW4x/.."} {
		if _, err := e.svc.Preview(ctxTest, tok); !errors.Is(err, call.ErrGuestLinkInvalid) {
			t.Errorf("Preview(%q): %v", tok, err)
		}
	}
	// Чата уже нет — ссылка недействительна; сбой базы — как есть.
	e.rooms.EXPECT().SnapshotByGuestLink(linkToken).Return(groupRoom(link), true).Times(2)
	e.chats.EXPECT().Get(gomock.Any(), chatID).Return(chat.Chat{}, chat.ErrChatNotFound)
	if _, err := e.svc.Preview(ctxTest, linkToken); !errors.Is(err, call.ErrGuestLinkInvalid) {
		t.Errorf("chat gone: %v", err)
	}
	e.chats.EXPECT().Get(gomock.Any(), chatID).Return(chat.Chat{}, errDB)
	if _, err := e.svc.Preview(ctxTest, linkToken); !errors.Is(err, errDB) {
		t.Errorf("db down: %v", err)
	}
}

func TestCreateSession(t *testing.T) {
	e := newEnv(t)
	link := &call.GuestLink{Token: linkToken, CallID: callA}
	e.rooms.EXPECT().SnapshotByGuestLink(linkToken).Return(groupRoom(link), true)
	var issued call.GuestSession
	e.tokens.EXPECT().Issue(gomock.Any()).DoAndReturn(func(gs call.GuestSession) error {
		issued = gs
		return nil
	})

	s, err := e.svc.CreateSession(ctxTest, linkToken, "  Катя  ")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Token) != 43 || !tokenPattern.MatchString(s.Token) || s.CallID != callA {
		t.Errorf("session = %+v", s)
	}
	if issued.TokenHash != sha256.Sum256([]byte(s.Token)) || issued.CallID != callA || issued.Name != "Катя" ||
		!issued.CreatedAt.Equal(now) || !issued.ExpiresAt.Equal(now.Add(guest.DefaultTokenTTL)) {
		t.Errorf("issued = %+v", issued)
	}
	want := call.Peer{ID: issued.PeerID, IsGuest: true, Name: "Катя", MicAvailable: true, JoinedAt: now}
	if s.Peer != want || !tokenPattern.MatchString(string(s.Peer.ID)) {
		t.Errorf("peer = %+v, want %+v", s.Peer, want)
	}
	if strings.Contains(s.Token, string(s.Peer.ID)) {
		t.Error("token must not contain the peer id")
	}
}

func TestCreateSessionErrors(t *testing.T) {
	e := newEnv(t)
	link := &call.GuestLink{Token: linkToken, CallID: callA}

	// Имя проверяется до ссылки: пустое, из пробелов, 33 символа.
	for name, want := range map[string]error{
		"":                      field.ErrRequired,
		"   ":                   field.ErrRequired,
		strings.Repeat("я", 33): field.ErrTooLong,
	} {
		_, err := e.svc.CreateSession(ctxTest, linkToken, name)
		var ve *chat.ValidationError
		if !errors.As(err, &ve) || !errors.Is(ve.Fields["name"], want) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	// 32 символа — можно.
	e.rooms.EXPECT().SnapshotByGuestLink(linkToken).Return(groupRoom(link), true)
	e.tokens.EXPECT().Issue(gomock.Any()).Return(nil)
	if _, err := e.svc.CreateSession(ctxTest, linkToken, strings.Repeat("я", 32)); err != nil {
		t.Errorf("32 chars: %v", err)
	}

	// Ссылка недействительна.
	e.rooms.EXPECT().SnapshotByGuestLink(linkToken).Return(call.Snapshot{}, false)
	if _, err := e.svc.CreateSession(ctxTest, linkToken, "Катя"); !errors.Is(err, call.ErrGuestLinkInvalid) {
		t.Errorf("invalid link: %v", err)
	}
	// Комната заполнена (вместе с переподключающимися и гостями).
	full := groupRoom(link)
	full.Peers = append(full.Peers, call.Peer{ID: "p4-000000000000000"}, call.Peer{ID: "p5-000000000000000"})
	e.rooms.EXPECT().SnapshotByGuestLink(linkToken).Return(full, true)
	if _, err := e.svc.CreateSession(ctxTest, linkToken, "Катя"); !errors.Is(err, call.ErrRoomFull) {
		t.Errorf("full room: %v", err)
	}
	// Хранилище отказало.
	e.rooms.EXPECT().SnapshotByGuestLink(linkToken).Return(groupRoom(link), true)
	e.tokens.EXPECT().Issue(gomock.Any()).Return(call.ErrGuestTokenExists)
	if _, err := e.svc.CreateSession(ctxTest, linkToken, "Катя"); !errors.Is(err, call.ErrGuestTokenExists) {
		t.Errorf("issue failure: %v", err)
	}
}

func TestAuthenticateGuest(t *testing.T) {
	e := newEnv(t)
	const token = "guest-token"
	hash := sha256.Sum256([]byte(token))
	gs := call.GuestSession{
		TokenHash: hash, PeerID: "new-guest-peer-001", Name: "Катя", CallID: callA,
		CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}

	// До входа в комнату — место из сессии.
	e.tokens.EXPECT().Lookup(hash).Return(gs, true)
	e.rooms.EXPECT().Snapshot(callA).Return(groupRoom(nil), true)
	p, err := e.sessions.AuthenticateGuest(ctxTest, token)
	if err != nil {
		t.Fatal(err)
	}
	if p.Peer.ID != gs.PeerID || !p.Peer.IsGuest || p.Peer.Name != "Катя" || p.Call.CallID != callA || len(p.Call.Participants) != 3 {
		t.Errorf("principal = %+v", p)
	}

	// Гость уже в комнате — его место из комнаты.
	gs.PeerID = "guest-peer-0000001"
	e.tokens.EXPECT().Lookup(hash).Return(gs, true)
	e.rooms.EXPECT().Snapshot(callA).Return(groupRoom(nil), true)
	if p, err := e.sessions.AuthenticateGuest(ctxTest, token); err != nil || p.Peer.ConnID != "g" {
		t.Errorf("joined guest = %+v, %v", p, err)
	}
}

func TestAuthenticateGuestRejects(t *testing.T) {
	e := newEnv(t)
	const token = "guest-token"
	hash := sha256.Sum256([]byte(token))
	gs := call.GuestSession{TokenHash: hash, PeerID: "guest-peer-0000001", CallID: callA, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}

	if _, err := e.sessions.AuthenticateGuest(ctxTest, ""); !errors.Is(err, user.ErrUnauthorized) {
		t.Errorf("empty token: %v", err)
	}
	e.tokens.EXPECT().Lookup(hash).Return(call.GuestSession{}, false)
	if _, err := e.sessions.AuthenticateGuest(ctxTest, token); !errors.Is(err, user.ErrUnauthorized) {
		t.Errorf("unknown token: %v", err)
	}

	// Срок вышел ровно сейчас — токен удаляется.
	*e.clock = gs.ExpiresAt
	e.tokens.EXPECT().Lookup(hash).Return(gs, true)
	e.tokens.EXPECT().Revoke(hash).Return(true)
	if _, err := e.sessions.AuthenticateGuest(ctxTest, token); !errors.Is(err, user.ErrUnauthorized) {
		t.Errorf("expired token: %v", err)
	}
	*e.clock = now

	// Комната закрылась или не в active — гаснут все токены звонка.
	ringing := groupRoom(nil)
	ringing.State = call.StateRinging
	for _, room := range []struct {
		snap call.Snapshot
		ok   bool
	}{{call.Snapshot{}, false}, {ringing, true}} {
		e.tokens.EXPECT().Lookup(hash).Return(gs, true)
		e.rooms.EXPECT().Snapshot(callA).Return(room.snap, room.ok)
		e.tokens.EXPECT().RevokeCall(callA).Return(1)
		if _, err := e.sessions.AuthenticateGuest(ctxTest, token); !errors.Is(err, user.ErrUnauthorized) {
			t.Errorf("closed room: %v", err)
		}
	}
}

func TestSessionsRevokeAndCleanup(t *testing.T) {
	e := newEnv(t)
	e.tokens.EXPECT().Revoke(sha256.Sum256([]byte("tok"))).Return(true)
	if !e.sessions.RevokeToken(ctxTest, "tok") {
		t.Error("RevokeToken")
	}
	e.tokens.EXPECT().RevokePeer(call.PeerID("p")).Return(false)
	if e.sessions.RevokePeer(ctxTest, "p") {
		t.Error("RevokePeer")
	}
	e.tokens.EXPECT().RevokeCall(callA).Return(2)
	if n := e.sessions.RevokeCall(ctxTest, callA); n != 2 {
		t.Errorf("RevokeCall = %d", n)
	}

	closed, alive := call.ID{0xc}, callA
	e.tokens.EXPECT().DeleteExpired(now).Return(1)
	e.tokens.EXPECT().CallIDs().Return([]call.ID{closed, alive})
	e.rooms.EXPECT().Snapshot(closed).Return(call.Snapshot{}, false)
	e.rooms.EXPECT().Snapshot(alive).Return(groupRoom(nil), true)
	e.tokens.EXPECT().RevokeCall(closed).Return(3)
	if n := e.sessions.Cleanup(ctxTest); n != 4 {
		t.Errorf("Cleanup = %d, want 4", n)
	}
}

// Рассылка берёт ссылку из перечитанного снимка: если между отзывом и
// рассылкой ссылку создали заново, уходит новая ссылка, а не устаревший null;
// закрылась комната — ничего не уходит.
func TestPublishSendsCurrentLink(t *testing.T) {
	e := newEnv(t)
	fresh := &call.GuestLink{Token: "bmV3TGlua1Rva2VuMDAwMDAx", CallID: callA}
	e.member(borisID, nil)
	e.rooms.EXPECT().RevokeGuestLink(chatID, borisID).Return(groupRoom(nil), true, nil)
	e.rooms.EXPECT().Snapshot(callA).Return(groupRoom(fresh), true)
	e.events.EXPECT().ToConns(gomock.Any(), []realtime.ConnID{"a"},
		call.GuestLinkChanged{CallID: callA, Link: fresh, BaseURL: "https://stream.local"})
	if err := e.svc.RevokeLink(ctxTest, chatID, borisID); err != nil {
		t.Fatal(err)
	}

	e.member(annaID, nil)
	e.rooms.EXPECT().CreateGuestLink(chatID, annaID, gomock.Any()).Return(groupRoom(fresh), true, nil)
	e.rooms.EXPECT().Snapshot(callA).Return(call.Snapshot{}, false)
	if _, _, err := e.svc.CreateLink(ctxTest, chatID, annaID); err != nil {
		t.Fatal(err)
	}
}
