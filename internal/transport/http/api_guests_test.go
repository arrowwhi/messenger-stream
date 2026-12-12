package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/config"
	dcall "github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
)

const (
	guestGroupID   int64 = 10 // группа Анны
	guestForeignID int64 = 20 // чужая группа
	guestBaseURL         = "https://stream.local"
)

// guestChatRepo — чтение чатов и участия: Анна (1) и пользователи 2–6 —
// участники guestGroupID; guestForeignID существует, но Анна в нём не состоит.
type guestChatRepo struct{}

func (guestChatRepo) Get(_ context.Context, chatID int64) (chat.Chat, error) {
	switch chatID {
	case guestGroupID:
		return chat.Chat{ID: chatID, Type: chat.TypeGroup, Title: "Поход на выходных"}, nil
	case guestForeignID:
		return chat.Chat{ID: chatID, Type: chat.TypeGroup, Title: "Чужие"}, nil
	}
	return chat.Chat{}, chat.ErrChatNotFound
}

type guestMemberRepo struct{}

func (guestMemberRepo) Get(_ context.Context, chatID, userID int64) (chat.Member, error) {
	switch {
	case chatID == guestGroupID && userID >= 1 && userID <= 6:
		return chat.Member{ChatID: chatID, UserID: userID}, nil
	case chatID == guestGroupID || chatID == guestForeignID:
		return chat.Member{}, chat.ErrNotMember
	}
	return chat.Member{}, chat.ErrChatNotFound
}

// recordedEvents — call.GuestLinkPublisher, записывающий рассылку по
// соединениям пользователей в звонке (как сигнализация звонков: снимок
// перечитывается в момент рассылки).
type recordedEvents struct {
	rooms *memory.CallStore
	// pubMu — как блокировка сигнализации: «перечитать и поставить» целиком.
	pubMu  sync.Mutex
	mu     sync.Mutex
	frames []string
	last   realtime.Event
}

func (r *recordedEvents) PublishGuestLink(_ context.Context, callID dcall.ID, baseURL string) {
	r.pubMu.Lock()
	defer r.pubMu.Unlock()
	snap, ok := r.rooms.Snapshot(callID)
	if !ok {
		return
	}
	var conns []realtime.ConnID
	for _, p := range snap.Peers {
		if !p.IsGuest && p.ConnID != "" {
			conns = append(conns, realtime.ConnID(p.ConnID))
		}
	}
	if len(conns) > 0 {
		r.record(conns, dcall.GuestLinkChanged{CallID: snap.ID, Link: snap.GuestLink, BaseURL: baseURL})
	}
}

func (r *recordedEvents) record(conns []realtime.ConnID, e realtime.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	link := "null"
	if ev, ok := e.(dcall.GuestLinkChanged); ok && ev.Link != nil {
		link = ev.Link.Token
	}
	r.frames = append(r.frames, fmt.Sprintf("%v:%s", conns, link))
	r.last = e
}

func (r *recordedEvents) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.frames
	r.frames = nil
	return out
}

// guestEnv — настоящие сценарии гостей поверх хранилищ в памяти.
type guestEnv struct {
	rooms    *memory.CallStore
	tokens   *memory.GuestTokenStore
	sessions *guest.Sessions
	events   *recordedEvents
	clock    time.Time
	mu       sync.Mutex
	h        http.Handler
}

func newGuestEnv(t *testing.T) *guestEnv {
	t.Helper()
	return newGuestEnvURL(t, guestBaseURL)
}

func newGuestEnvURL(t *testing.T, baseURL string) *guestEnv {
	t.Helper()
	e := &guestEnv{
		rooms:  memory.NewCallStore(),
		tokens: memory.NewGuestTokenStore(),
		clock:  apiNow,
	}
	e.events = &recordedEvents{rooms: e.rooms}
	now := func() time.Time {
		e.mu.Lock()
		defer e.mu.Unlock()
		return e.clock
	}
	svc, err := guest.NewService(guest.Deps{
		Rooms: e.rooms, Tokens: e.tokens, Chats: guestChatRepo{}, Members: guestMemberRepo{},
		Links: e.events, PublicURL: baseURL, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.sessions, err = guest.NewSessions(guest.SessionsDeps{Rooms: e.rooms, Tokens: e.tokens})
	if err != nil {
		t.Fatal(err)
	}
	e.h = newAPIHandler(t, &fakeAuth{}, APIDeps{
		ICE:         newICEService(t, "test-secret-0123456789abcdef0123456789"),
		Guests:      middleware.GuestAuth(e.sessions),
		GuestLinks:  svc,
		GuestAccess: svc,
	})
	return e
}

func (e *guestEnv) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.clock = e.clock.Add(d)
}

// join входит пользователем userID в звонок группы с соединения conn.
func (e *guestEnv) join(t *testing.T, userID int64, conn string) dcall.JoinResult {
	t.Helper()
	res, err := e.rooms.Join(dcall.JoinInput{
		ChatID: guestGroupID, Kind: dcall.KindGroup, Title: "Поход на выходных",
		Peer: dcall.Peer{
			ID: dcall.PeerID(fmt.Sprintf("user-peer-%08d", userID)), ConnID: dcall.ConnID(conn),
			UserID: userID, Name: fmt.Sprintf("user %d", userID), MicAvailable: true,
		},
		Now: apiNow, NewCallID: dcall.ID{0x7b, 1},
	})
	if err != nil {
		t.Fatalf("join user %d: %v", userID, err)
	}
	return res
}

type guestLinkBody struct {
	Token string `json:"token"`
	URL   string `json:"url"`
}

func decodeInto(t *testing.T, body []byte, out any) {
	t.Helper()
	if err := json.Unmarshal(body, out); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
}

func TestAPI_GuestLinkLifecycle(t *testing.T) {
	e := newGuestEnv(t)
	target := fmt.Sprintf("/api/chats/%d/call/guest-link", guestGroupID)
	userCall := func(method string) call { return call{method: method, target: target, token: goodToken} }

	// Без сессии — 401; звонка нет — Анна не в звонке (403).
	expectError(t, do(e.h, call{method: http.MethodPost, target: target}), http.StatusUnauthorized, "unauthorized")
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		expectError(t, do(e.h, userCall(m)), http.StatusForbidden, "not_in_call")
	}
	// В звонке Борис, Анны нет — всё равно 403.
	e.join(t, 2, "b")
	expectError(t, do(e.h, userCall(http.MethodPost)), http.StatusForbidden, "not_in_call")
	// Чужой чат и несуществующий — 404 (неотличимо).
	for _, chatID := range []int64{guestForeignID, 999} {
		for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			expectError(t, do(e.h, call{method: m, target: fmt.Sprintf("/api/chats/%d/call/guest-link", chatID), token: goodToken}),
				http.StatusNotFound, "not_found")
		}
	}
	// Некорректный chat_id — 400.
	expectError(t, do(e.h, call{method: http.MethodPost, target: "/api/chats/0/call/guest-link", token: goodToken}),
		http.StatusBadRequest, "bad_request")

	e.join(t, 1, "a")
	// Ссылки ещё нет — GET 404, DELETE 204 без события.
	expectError(t, do(e.h, userCall(http.MethodGet)), http.StatusNotFound, "not_found")
	if rec := do(e.h, userCall(http.MethodDelete)); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke without link: %d %s", rec.Code, rec.Body.String())
	}
	if got := e.events.take(); len(got) != 0 {
		t.Fatalf("events after no-op revoke: %v", got)
	}

	// Origin на изменяющих операциях — 403 до сервиса.
	for _, m := range []string{http.MethodPost, http.MethodDelete} {
		c := userCall(m)
		c.origin = "-"
		expectError(t, do(e.h, c), http.StatusForbidden, "origin_invalid")
		c.origin = "https://evil.example"
		expectError(t, do(e.h, c), http.StatusForbidden, "origin_invalid")
	}

	// Создание — 201, событие соединениям пользователей в звонке.
	rec := do(e.h, userCall(http.MethodPost))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	schematest.ValidateJSON(t, "schemas/GuestLink.yaml", rec.Body.Bytes())
	var link guestLinkBody
	decodeInto(t, rec.Body.Bytes(), &link)
	if link.URL != guestBaseURL+"/g/"+link.Token {
		t.Errorf("link = %+v", link)
	}
	if got := e.events.take(); len(got) != 1 || got[0] != "[b a]:"+link.Token {
		t.Errorf("events after create = %v", got)
	}

	// Повтор — 200 с той же ссылкой, без события; GET — та же.
	for _, m := range []string{http.MethodPost, http.MethodGet} {
		rec = do(e.h, userCall(m))
		var again guestLinkBody
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", m, rec.Code, rec.Body.String())
		}
		decodeInto(t, rec.Body.Bytes(), &again)
		if again != link {
			t.Errorf("%s link = %+v, want %+v", m, again, link)
		}
	}
	if got := e.events.take(); len(got) != 0 {
		t.Errorf("events after repeated create = %v", got)
	}

	// Отзыв — 204, событие с null; ссылка больше не работает.
	if rec := do(e.h, userCall(http.MethodDelete)); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	if got := e.events.take(); len(got) != 1 || got[0] != "[b a]:null" {
		t.Errorf("events after revoke = %v", got)
	}
	expectError(t, do(e.h, call{method: http.MethodGet, target: "/api/guest/" + link.Token}), http.StatusNotFound, "guest_link_invalid")
	expectError(t, do(e.h, call{method: http.MethodPost, target: "/api/guest/" + link.Token + "/session", body: `{"name":"Катя"}`}),
		http.StatusNotFound, "guest_link_invalid")
	expectError(t, do(e.h, userCall(http.MethodGet)), http.StatusNotFound, "not_found")
}

func TestAPI_GuestSessionFlow(t *testing.T) {
	e := newGuestEnv(t)
	e.join(t, 1, "a")
	rec := do(e.h, call{method: http.MethodPost, target: fmt.Sprintf("/api/chats/%d/call/guest-link", guestGroupID), token: goodToken})
	var link guestLinkBody
	decodeInto(t, rec.Body.Bytes(), &link)
	previewPath := "/api/guest/" + link.Token
	sessionPath := previewPath + "/session"

	// Страница входа без сессии.
	rec = do(e.h, call{method: http.MethodGet, target: previewPath})
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/GuestLinkPreview", rec.Body.Bytes())
	var preview struct {
		ChatTitle    string `json:"chat_title"`
		Count        int    `json:"count"`
		Capacity     int    `json:"capacity"`
		Participants []struct {
			UserID *int64 `json:"user_id"`
		} `json:"participants"`
	}
	decodeInto(t, rec.Body.Bytes(), &preview)
	if preview.ChatTitle != "Поход на выходных" || preview.Count != 1 || preview.Capacity != 5 ||
		len(preview.Participants) != 1 || preview.Participants[0].UserID == nil {
		t.Errorf("preview = %s", rec.Body.String())
	}
	// Несуществующая ссылка и кривой токен — 404 guest_link_invalid.
	for _, tok := range []string{"Z3Vlc3RMaW5rVG9rZW4x", "short", "bad%20token%20value%20x"} {
		expectError(t, do(e.h, call{method: http.MethodGet, target: "/api/guest/" + tok}), http.StatusNotFound, "guest_link_invalid")
	}

	// Имя: пустое, из пробелов, 33 символа — 422 с полем name.
	for _, name := range []string{"", "   ", strings.Repeat("я", 33)} {
		body, _ := json.Marshal(map[string]string{"name": name})
		errBody := expectError(t, do(e.h, call{method: http.MethodPost, target: sessionPath, body: string(body)}),
			http.StatusUnprocessableEntity, "validation_failed")
		if fields, _ := errBody["fields"].(map[string]any); fields["name"] == nil {
			t.Errorf("name %q: fields = %v", name, errBody["fields"])
		}
	}
	// Без тела, не JSON — 400; без Origin — 403.
	expectError(t, do(e.h, call{method: http.MethodPost, target: sessionPath}), http.StatusBadRequest, "bad_request")
	expectError(t, do(e.h, call{method: http.MethodPost, target: sessionPath, body: `{"name":`}), http.StatusBadRequest, "bad_request")
	expectError(t, do(e.h, call{method: http.MethodPost, target: sessionPath, body: `{"name":"Катя"}`, origin: "-"}),
		http.StatusForbidden, "origin_invalid")

	// Сессия — 201.
	rec = do(e.h, call{method: http.MethodPost, target: sessionPath, body: `{"name":"  Катя "}`})
	if rec.Code != http.StatusCreated {
		t.Fatalf("session: %d %s", rec.Code, rec.Body.String())
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/GuestSession", rec.Body.Bytes())
	var sess struct {
		GuestToken string `json:"guest_token"`
		CallID     string `json:"call_id"`
		Peer       struct {
			PeerID  string `json:"peer_id"`
			Name    string `json:"name"`
			IsGuest bool   `json:"is_guest"`
		} `json:"peer"`
	}
	decodeInto(t, rec.Body.Bytes(), &sess)
	room, _ := e.rooms.SnapshotByChat(guestGroupID)
	if sess.GuestToken == "" || sess.CallID != room.ID.String() || sess.Peer.Name != "Катя" || !sess.Peer.IsGuest {
		t.Errorf("session = %s", rec.Body.String())
	}

	// ICE по Bearer — TURN с id гостя.
	rec = do(e.h, call{method: http.MethodGet, target: "/api/calls/ice", bearer: sess.GuestToken})
	cfg := iceOK(t, rec)
	if u := cfg.IceServers[1].Username; u == nil || !strings.HasSuffix(*u, ":g-"+sess.Peer.PeerID) {
		t.Errorf("guest ICE = %s", rec.Body.String())
	}
	// Любая другая операция Bearer не принимает.
	for _, c := range []call{
		{method: http.MethodGet, target: "/api/me"},
		{method: http.MethodGet, target: "/api/chats"},
		{method: http.MethodGet, target: fmt.Sprintf("/api/chats/%d/call/guest-link", guestGroupID)},
		{method: http.MethodPost, target: fmt.Sprintf("/api/chats/%d/call/guest-link", guestGroupID)},
		{method: http.MethodDelete, target: fmt.Sprintf("/api/chats/%d/call/guest-link", guestGroupID)},
	} {
		c.bearer = sess.GuestToken
		expectError(t, do(e.h, c), http.StatusUnauthorized, "unauthorized")
	}
	// Неизвестный токен — 401.
	expectError(t, do(e.h, call{method: http.MethodGet, target: "/api/calls/ice", bearer: "unknown-token"}),
		http.StatusUnauthorized, "unauthorized")

	// Комната заполнена: 5 мест — 409 (сессии без входа места не занимают).
	for uid := int64(2); uid <= 5; uid++ {
		e.join(t, uid, fmt.Sprintf("c%d", uid))
	}
	expectError(t, do(e.h, call{method: http.MethodPost, target: sessionPath, body: `{"name":"Лена"}`}),
		http.StatusConflict, "room_full")

	// Срока у токена нет: через двое суток он действует, пока идёт звонок.
	e.advance(48 * time.Hour)
	iceOK(t, do(e.h, call{method: http.MethodGet, target: "/api/calls/ice", bearer: sess.GuestToken}))
}

func TestAPI_GuestTokenDiesWithRoom(t *testing.T) {
	e := newGuestEnv(t)
	res := e.join(t, 1, "a")
	rec := do(e.h, call{method: http.MethodPost, target: fmt.Sprintf("/api/chats/%d/call/guest-link", guestGroupID), token: goodToken})
	var link guestLinkBody
	decodeInto(t, rec.Body.Bytes(), &link)
	rec = do(e.h, call{method: http.MethodPost, target: "/api/guest/" + link.Token + "/session", body: `{"name":"Катя"}`})
	var sess struct {
		GuestToken string `json:"guest_token"`
	}
	decodeInto(t, rec.Body.Bytes(), &sess)
	iceOK(t, do(e.h, call{method: http.MethodGet, target: "/api/calls/ice", bearer: sess.GuestToken}))

	// Последний пользователь ушёл — комната, ссылка и токен гаснут.
	if _, err := e.rooms.Leave("a", res.Room.ID, apiNow); err != nil {
		t.Fatal(err)
	}
	expectError(t, do(e.h, call{method: http.MethodGet, target: "/api/calls/ice", bearer: sess.GuestToken}),
		http.StatusUnauthorized, "unauthorized")
	expectError(t, do(e.h, call{method: http.MethodGet, target: "/api/guest/" + link.Token}), http.StatusNotFound, "guest_link_invalid")
	if n := e.tokens.Len(); n != 0 {
		t.Errorf("tokens left after closed room: %d", n)
	}
}

// fakeGuestLinks — сценарии ссылки, отвечающие заданной ошибкой.
type fakeGuestLinks struct{ err error }

func (f fakeGuestLinks) GetLink(context.Context, int64, int64) (guest.Link, error) {
	return guest.Link{}, f.err
}

func (f fakeGuestLinks) CreateLink(context.Context, int64, int64) (guest.Link, bool, error) {
	return guest.Link{}, false, f.err
}

func (f fakeGuestLinks) RevokeLink(context.Context, int64, int64) error { return f.err }

func TestAPI_GuestLinkErrorMapping(t *testing.T) {
	target := fmt.Sprintf("/api/chats/%d/call/guest-link", guestGroupID)
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{dcall.ErrGroupOnly, http.StatusUnprocessableEntity, "group_only"},
		{dcall.ErrNotInCall, http.StatusForbidden, "not_in_call"},
		{chat.ErrNotMember, http.StatusNotFound, "not_found"},
		{guest.ErrLinkNotFound, http.StatusNotFound, "not_found"},
		{errors.New("boom"), http.StatusInternalServerError, "internal"},
	} {
		h := newAPIHandler(t, &fakeAuth{}, APIDeps{GuestLinks: fakeGuestLinks{err: tc.err}})
		for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			expectError(t, do(h, call{method: m, target: target, token: goodToken}), tc.status, tc.code)
		}
	}
}

// Одновременные создание и отзыв ссылки: кадры могут прийти в любом порядке,
// но последний разосланный call.guest_link соответствует итоговой ссылке.
func TestAPI_GuestLinkEventsConverge(t *testing.T) {
	for round := range 20 {
		e := newGuestEnv(t)
		e.join(t, 1, "a")
		target := fmt.Sprintf("/api/chats/%d/call/guest-link", guestGroupID)
		var wg sync.WaitGroup
		for i := range 8 {
			method := http.MethodPost
			if i%2 == 1 {
				method = http.MethodDelete
			}
			wg.Go(func() {
				if rec := do(e.h, call{method: method, target: target, token: goodToken}); rec.Code >= 300 {
					t.Errorf("%s: %d %s", method, rec.Code, rec.Body.String())
				}
			})
		}
		wg.Wait()

		frames := e.events.take()
		snap, _ := e.rooms.SnapshotByChat(guestGroupID)
		want := "[a]:null"
		if snap.GuestLink != nil {
			want = "[a]:" + snap.GuestLink.Token
		}
		if len(frames) == 0 || frames[len(frames)-1] != want {
			t.Fatalf("round %d: last frame of %v, want %s", round, frames, want)
		}
	}
}

// В dev без PUBLIC_URL адрес ссылки всё равно абсолютный (format: uri), и в
// REST, и в кадре call.guest_link — один и тот же.
func TestAPI_GuestLinkURLWithoutPublicURL(t *testing.T) {
	e := newGuestEnvURL(t, config.HTTP{Port: "8080"}.BaseURL())
	e.join(t, 1, "a")
	rec := do(e.h, call{method: http.MethodPost, target: fmt.Sprintf("/api/chats/%d/call/guest-link", guestGroupID), token: goodToken})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}
	schematest.ValidateJSON(t, "schemas/GuestLink.yaml", rec.Body.Bytes())
	var link guestLinkBody
	decodeInto(t, rec.Body.Bytes(), &link)
	if link.URL != "http://localhost:8080/g/"+link.Token {
		t.Errorf("url = %q", link.URL)
	}
	e.events.mu.Lock()
	ev, _ := e.events.last.(dcall.GuestLinkChanged)
	e.events.mu.Unlock()
	if ev.Link == nil || converter.GuestLink(*ev.Link, ev.BaseURL).Url != link.URL {
		t.Errorf("call.guest_link url differs from REST: %+v", ev)
	}
}
