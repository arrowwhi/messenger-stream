//go:build integration

package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws"
	wsdto "github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
)

// chatQuiet — сколько ждать, чтобы убедиться, что кадра не будет.
const chatQuiet = 300 * time.Millisecond

// frameDefs — определение кадра в api/ws/protocol.yaml по типу.
var frameDefs = map[wsdto.Type]string{
	wsdto.TypeReady:           "ServerReady",
	wsdto.TypeMessageNew:      "ServerMessageNew",
	wsdto.TypeMessageReaction: "ServerMessageReaction",
	wsdto.TypeChatRead:        "ServerChatRead",
	wsdto.TypeChatCreated:     "ServerChatCreated",
	wsdto.TypeChatUpdated:     "ServerChatUpdated",
	wsdto.TypeChatRemoved:     "ServerChatRemoved",
}

// chatUser — пользователь теста: сессия для REST и одно соединение /ws,
// кадры которого читает фоновая горутина.
type chatUser struct {
	t      *testing.T
	ctx    context.Context
	name   string
	id     int64
	base   string
	token  string
	frames chan []byte
}

func newChatUser(ctx context.Context, t *testing.T, addr string, id int64, login string) *chatUser {
	t.Helper()
	base := "http://" + addr
	u := &chatUser{t: t, ctx: ctx, name: login, id: id, base: base, token: wsLogin(ctx, t, base, login), frames: make(chan []byte, 64)}
	c := wsDial(ctx, t, addr, u.token)
	go func() {
		defer close(u.frames)
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			u.frames <- data
		}
	}()
	var ready wsdto.ReadyPayload
	u.expect(wsdto.TypeReady, &ready)
	if ready.UserID == nil || *ready.UserID != id {
		t.Fatalf("%s: ready %+v", login, ready)
	}
	return u
}

// expect — следующий кадр соединения должен быть типа want; он проверяется по
// схеме протокола и разбирается в out.
func (u *chatUser) expect(want wsdto.Type, out any) {
	u.t.Helper()
	select {
	case data, ok := <-u.frames:
		if !ok {
			u.t.Fatalf("%s: connection closed, want %s", u.name, want)
		}
		var f struct {
			Type    wsdto.Type      `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(data, &f); err != nil {
			u.t.Fatalf("%s: frame %q: %v", u.name, data, err)
		}
		if f.Type != want {
			u.t.Fatalf("%s: frame %s %s, want %s", u.name, f.Type, f.Payload, want)
		}
		schematest.ValidateJSON(u.t, "ws/protocol.yaml#/definitions/"+frameDefs[want], data)
		if out != nil {
			if err := json.Unmarshal(f.Payload, out); err != nil {
				u.t.Fatalf("%s: payload %s: %v", u.name, f.Payload, err)
			}
		}
	case <-time.After(5 * time.Second):
		u.t.Fatalf("%s: no %s frame", u.name, want)
	}
}

// quiet — кадров нет.
func (u *chatUser) quiet() {
	u.t.Helper()
	select {
	case data := <-u.frames:
		u.t.Fatalf("%s: unexpected frame %s", u.name, data)
	case <-time.After(chatQuiet):
	}
}

// api выполняет запрос REST от имени пользователя; schema — ссылка на схему
// успешного ответа (пусто — не проверять), out — куда разобрать тело.
func (u *chatUser) api(method, path string, body any, wantStatus int, schema string, out any) {
	u.t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			u.t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(u.ctx, method, u.base+path, r)
	if err != nil {
		u.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Origin", u.base)
	req.AddCookie(&http.Cookie{Name: middleware.SessionCookieName, Value: u.token})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		u.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		u.t.Fatal(err)
	}
	if resp.StatusCode != wantStatus {
		u.t.Fatalf("%s: %s %s: status %d, want %d; body %s", u.name, method, path, resp.StatusCode, wantStatus, raw)
	}
	if wantStatus >= 400 {
		schematest.ValidateJSON(u.t, "openapi.yaml#/components/schemas/Error", raw)
	} else if schema != "" {
		schematest.ValidateJSON(u.t, schema, raw)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			u.t.Fatalf("%s %s: body %s: %v", method, path, raw, err)
		}
	}
}

const (
	schemaChat      = "schemas/Chat.yaml"
	schemaMessage   = "schemas/Message.yaml"
	schemaReactions = "schemas/MessageReactions.yaml"
	schemaChatList  = "openapi.yaml#/components/schemas/ChatList"
	schemaMembers   = "openapi.yaml#/components/schemas/MemberList"
	schemaPage      = "openapi.yaml#/components/schemas/MessagePage"
)

// TestChats_EndToEnd — настоящий сервер (маршруты, хаб, сервис чатов, как в
// app) и PostgreSQL: переписка двоих, группа из трёх, удаление участника;
// посторонний не получает ни одного события.
func TestChats_EndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), wsTestOverallTimeout)
	defer cancel()

	pool := startWSTestPostgres(ctx, t)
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
	for _, login := range []string{"anna", "boris", "vera", "gleb"} {
		u, err := authSvc.CreateUser(ctx, login, login, "", wsTestPassword)
		if err != nil {
			t.Fatalf("create %s: %v", login, err)
		}
		ids[login] = u.ID
	}

	hub, err := ws.NewHub(ws.Deps{Auth: authSvc, Members: postgres.NewChatMemberRepo(pool)}, ws.HubConfig{})
	if err != nil {
		t.Fatal(err)
	}
	chatSvc, err := chatuc.NewService(chatuc.Deps{
		Chats: postgres.NewChatRepo(pool), Members: postgres.NewChatMemberRepo(pool),
		Messages: postgres.NewChatMessageRepo(pool), Reactions: postgres.NewChatReactionRepo(pool),
		Tx: postgres.NewTransactor(pool), Events: hub,
	})
	if err != nil {
		t.Fatal(err)
	}

	addr := freeAddr(t)
	host, port, _ := net.SplitHostPort(addr)
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, DefaultTimeouts(wsTestShutdownTimeout), 0, health.New(), hub.Shutdown)
	if err != nil {
		t.Fatal(err)
	}
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA:     handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		WS:      hub,
		WSGuest: hub.GuestHandler(),
		API:     &APIDeps{Auth: authSvc, Chats: chatSvc, WSSessions: hub},
	})
	runCtx, stop := context.WithCancel(ctx)
	runErr := make(chan error, 1)
	runDone := make(chan struct{})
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

	anna := newChatUser(ctx, t, addr, ids["anna"], "anna")
	boris := newChatUser(ctx, t, addr, ids["boris"], "boris")
	vera := newChatUser(ctx, t, addr, ids["vera"], "vera")
	gleb := newChatUser(ctx, t, addr, ids["gleb"], "gleb") // посторонний

	// ---------- личный чат ----------
	var direct dto.Chat
	anna.api(http.MethodPost, "/api/chats/direct", map[string]any{"user_id": boris.id}, 201, schemaChat, &direct)
	if direct.Type != dto.ChatTypeDirect || direct.Peer == nil || direct.Peer.Id != boris.id {
		t.Fatalf("direct chat = %+v", direct)
	}
	var created wsdto.ChatPayload
	anna.expect(wsdto.TypeChatCreated, &created)
	if created.Chat.Id != direct.Id {
		t.Fatalf("chat.created %+v", created.Chat)
	}
	// Повтор — тот же чат, 200, без событий; собеседник пустой чат не видит.
	anna.api(http.MethodPost, "/api/chats/direct", map[string]any{"user_id": boris.id}, 200, schemaChat, nil)
	var borisList dto.ChatList
	boris.api(http.MethodGet, "/api/chats", nil, 200, schemaChatList, &borisList)
	if len(borisList.Items) != 0 {
		t.Fatalf("boris sees an empty direct chat: %+v", borisList.Items)
	}
	anna.api(http.MethodPost, "/api/chats/direct", map[string]any{"user_id": anna.id}, 422, "", nil)
	boris.quiet()

	// Первое сообщение: у Бориса чат появляется (chat.created), затем
	// message.new; указатель автора сдвигается — chat.read обоим.
	const clientID = "3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11"
	var first dto.Message
	anna.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/messages", direct.Id),
		map[string]any{"client_id": clientID, "text": "Привет!"}, 201, schemaMessage, &first)

	boris.expect(wsdto.TypeChatCreated, &created)
	if created.Chat.Id != direct.Id || created.Chat.UnreadCount != 1 || created.Chat.Peer == nil || created.Chat.Peer.Id != anna.id {
		t.Fatalf("boris chat.created %+v", created.Chat)
	}
	var msgNew wsdto.MessageNewPayload
	for _, u := range []*chatUser{boris, anna} {
		u.expect(wsdto.TypeMessageNew, &msgNew)
		if msgNew.Message.Id != first.Id {
			t.Fatalf("%s message.new %+v", u.name, msgNew.Message)
		}
		var read wsdto.ChatReadPayload
		u.expect(wsdto.TypeChatRead, &read)
		if read.UserID != anna.id || read.LastReadMessageID != first.Id {
			t.Fatalf("%s chat.read %+v", u.name, read)
		}
	}

	// Повтор с тем же client_id — 200, то же сообщение, без событий;
	// с другим текстом — 409.
	var again dto.Message
	anna.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/messages", direct.Id),
		map[string]any{"client_id": clientID, "text": "Привет!"}, 200, schemaMessage, &again)
	if again.Id != first.Id {
		t.Fatalf("retry returned %d, want %d", again.Id, first.Id)
	}
	anna.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/messages", direct.Id),
		map[string]any{"client_id": clientID, "text": "Другое"}, 409, "", nil)
	anna.quiet()
	boris.quiet()

	// Борис читает: chat.read обоим; повтор — 204 без событий.
	boris.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/read", direct.Id), map[string]any{"message_id": first.Id}, 204, "", nil)
	for _, u := range []*chatUser{anna, boris} {
		var read wsdto.ChatReadPayload
		u.expect(wsdto.TypeChatRead, &read)
		if read.UserID != boris.id || read.LastReadMessageID != first.Id {
			t.Fatalf("%s chat.read %+v", u.name, read)
		}
	}
	boris.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/read", direct.Id), map[string]any{"message_id": first.Id}, 204, "", nil)
	anna.quiet()

	// Ответ Бориса и реакция Анны на него: mine у каждого свой.
	var reply dto.Message
	boris.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/messages", direct.Id),
		map[string]any{"client_id": "7b6f1e2a-1c55-4d0e-8a7a-0f2b8f6b2c10", "text": "И тебе", "reply_to_id": first.Id}, 201, schemaMessage, &reply)
	if reply.ReplyTo == nil || reply.ReplyTo.Id != first.Id {
		t.Fatalf("reply = %+v", reply)
	}
	for _, u := range []*chatUser{anna, boris} {
		u.expect(wsdto.TypeMessageNew, nil)
		u.expect(wsdto.TypeChatRead, nil)
	}
	var reactions dto.MessageReactions
	anna.api(http.MethodPut, fmt.Sprintf("/api/messages/%d/reaction", reply.Id), map[string]any{"emoji": "🔥"}, 200, schemaReactions, &reactions)
	if len(reactions.Reactions) != 1 || !reactions.Reactions[0].Mine {
		t.Fatalf("reactions = %+v", reactions)
	}
	for _, tc := range []struct {
		u    *chatUser
		mine bool
	}{{anna, true}, {boris, false}} {
		var ev wsdto.MessageReactionPayload
		tc.u.expect(wsdto.TypeMessageReaction, &ev)
		if ev.MessageId != reply.Id || len(ev.Reactions) != 1 || ev.Reactions[0].Mine != tc.mine {
			t.Fatalf("%s message.reaction %+v", tc.u.name, ev)
		}
	}
	// Та же реакция ещё раз — без событий.
	anna.api(http.MethodPut, fmt.Sprintf("/api/messages/%d/reaction", reply.Id), map[string]any{"emoji": "🔥"}, 200, schemaReactions, nil)
	anna.quiet()
	boris.quiet()

	var page dto.MessagePage
	boris.api(http.MethodGet, fmt.Sprintf("/api/chats/%d/messages?after=0", direct.Id), nil, 200, schemaPage, &page)
	if len(page.Items) != 2 || page.Items[0].Id != first.Id {
		t.Fatalf("history = %+v", page)
	}
	boris.api(http.MethodGet, fmt.Sprintf("/api/chats/%d/messages?after=0&before=5", direct.Id), nil, 400, "", nil)
	gleb.api(http.MethodGet, fmt.Sprintf("/api/chats/%d", direct.Id), nil, 404, "", nil)

	// ---------- группа из трёх ----------
	var group dto.Chat
	anna.api(http.MethodPost, "/api/chats/group", map[string]any{"title": "Поход", "member_ids": []int64{boris.id, vera.id}}, 201, schemaChat, &group)
	if group.MemberCount != 3 || group.UnreadCount != 0 || group.LastMessage == nil {
		t.Fatalf("group = %+v", group)
	}
	for _, u := range []*chatUser{anna, boris, vera} {
		u.expect(wsdto.TypeChatCreated, &created)
		if created.Chat.Id != group.Id || created.Chat.UnreadCount != 0 {
			t.Fatalf("%s chat.created %+v", u.name, created.Chat)
		}
	}
	var members dto.MemberList
	vera.api(http.MethodGet, fmt.Sprintf("/api/chats/%d/members", group.Id), nil, 200, schemaMembers, &members)
	if len(members.Items) != 3 || !members.Items[0].IsOwner || members.Items[0].User.Id != anna.id {
		t.Fatalf("members = %+v", members)
	}
	boris.api(http.MethodPatch, fmt.Sprintf("/api/chats/%d", group.Id), map[string]any{"title": "Моё"}, 403, "", nil)
	anna.api(http.MethodPatch, fmt.Sprintf("/api/chats/%d", direct.Id), map[string]any{"title": "x"}, 422, "", nil)

	anna.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/messages", group.Id),
		map[string]any{"client_id": "11111111-2222-4333-8444-555555555555", "text": "Всем привет"}, 201, schemaMessage, nil)
	for _, u := range []*chatUser{anna, boris, vera} {
		u.expect(wsdto.TypeMessageNew, nil)
		u.expect(wsdto.TypeChatRead, nil)
	}

	// ---------- удаление участника ----------
	anna.api(http.MethodDelete, fmt.Sprintf("/api/chats/%d/members/%d", group.Id, vera.id), nil, 204, "", nil)
	var removed wsdto.ChatRemovedPayload
	vera.expect(wsdto.TypeChatRemoved, &removed)
	if removed.ChatID != group.Id {
		t.Fatalf("chat.removed %+v", removed)
	}
	for _, u := range []*chatUser{anna, boris} {
		u.expect(wsdto.TypeMessageNew, &msgNew)
		if msgNew.Message.System == nil {
			t.Fatalf("%s: member_removed is not system: %+v", u.name, msgNew.Message)
		}
		var updated wsdto.ChatPayload
		u.expect(wsdto.TypeChatUpdated, &updated)
		if updated.Chat.MemberCount != 2 {
			t.Fatalf("%s chat.updated %+v", u.name, updated.Chat)
		}
	}
	anna.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/messages", group.Id),
		map[string]any{"client_id": "11111111-2222-4333-8444-666666666666", "text": "Без Веры"}, 201, schemaMessage, nil)
	for _, u := range []*chatUser{anna, boris} {
		u.expect(wsdto.TypeMessageNew, nil)
		u.expect(wsdto.TypeChatRead, nil)
	}
	vera.quiet()
	vera.api(http.MethodGet, fmt.Sprintf("/api/chats/%d", group.Id), nil, 404, "", nil)
	vera.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/messages", group.Id),
		map[string]any{"client_id": "11111111-2222-4333-8444-777777777777", "text": "Я тут?"}, 404, "", nil)
	anna.api(http.MethodDelete, fmt.Sprintf("/api/chats/%d/members/%d", group.Id, anna.id), nil, 409, "", nil)

	// Борис выходит сам.
	boris.api(http.MethodDelete, fmt.Sprintf("/api/chats/%d/members/%d", group.Id, boris.id), nil, 204, "", nil)
	boris.expect(wsdto.TypeChatRemoved, nil)
	anna.expect(wsdto.TypeMessageNew, nil)
	anna.expect(wsdto.TypeChatUpdated, nil)

	var list dto.ChatList
	anna.api(http.MethodGet, "/api/chats?limit=1", nil, 200, schemaChatList, &list)
	if len(list.Items) != 1 || list.NextCursor == nil {
		t.Fatalf("first page = %+v", list)
	}
	anna.api(http.MethodGet, "/api/chats?limit=1&cursor="+*list.NextCursor, nil, 200, schemaChatList, &list)
	if len(list.Items) != 1 || list.NextCursor != nil {
		t.Fatalf("second page = %+v", list)
	}

	// Посторонний за всё время не получил ни одного кадра.
	for _, u := range []*chatUser{anna, boris, vera, gleb} {
		u.quiet()
	}
}
