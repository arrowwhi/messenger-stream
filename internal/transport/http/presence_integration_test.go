//go:build integration

package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws"
	wsdto "github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
	presenceuc "github.com/arrowwhi/messenger-stream/internal/usecase/presence"
)

// presenceGrace — пауза при уходе в тесте: заметно длиннее chatQuiet, чтобы
// «внутри паузы ничего» проверялось надёжно.
const presenceGrace = 800 * time.Millisecond

func init() {
	frameDefs[wsdto.TypePresenceSnapshot] = "ServerPresenceSnapshot"
	frameDefs[wsdto.TypePresenceChanged] = "ServerPresenceChanged"
}

// presenceConn — одно соединение /ws пользователя (вкладка, устройство).
type presenceConn struct {
	*chatUser
	ws *websocket.Conn
}

// presenceLogin — пользователь с сессией, но без соединения.
func presenceLogin(ctx context.Context, t *testing.T, addr string, id int64, login string) *chatUser {
	t.Helper()
	base := "http://" + addr
	return &chatUser{t: t, ctx: ctx, name: login, id: id, base: base, token: wsLogin(ctx, t, base, login)}
}

// open открывает новое соединение пользователя: ready, затем снимок
// присутствия — его возвращает отсортированным по user_id.
func open(ctx context.Context, t *testing.T, addr string, u *chatUser) (*presenceConn, []wsdto.PresenceUser) {
	t.Helper()
	cu := *u
	cu.frames = make(chan []byte, 64)
	c := wsDial(ctx, t, addr, u.token)
	go func() {
		defer close(cu.frames)
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			cu.frames <- data
		}
	}()
	pc := &presenceConn{chatUser: &cu, ws: c}
	var ready wsdto.ReadyPayload
	pc.expect(wsdto.TypeReady, &ready)
	if ready.UserID == nil || *ready.UserID != u.id {
		t.Fatalf("%s: ready %+v", u.name, ready)
	}
	return pc, pc.snapshot()
}

// snapshot — следующий кадр — presence.snapshot; список по user_id.
func (c *presenceConn) snapshot() []wsdto.PresenceUser {
	c.t.Helper()
	var p wsdto.PresenceSnapshotPayload
	c.expect(wsdto.TypePresenceSnapshot, &p)
	slices.SortFunc(p.Users, func(a, b wsdto.PresenceUser) int { return int(a.UserID - b.UserID) })
	return p.Users
}

// changed — следующий кадр — presence.changed про userID с online.
func (c *presenceConn) changed(userID int64, online bool) wsdto.PresenceUser {
	c.t.Helper()
	var p wsdto.PresenceUser
	c.expect(wsdto.TypePresenceChanged, &p)
	if p.UserID != userID || p.Online != online {
		c.t.Fatalf("%s: presence.changed %+v, want user %d online=%v", c.name, p, userID, online)
	}
	if online != (p.LastSeenAt == nil) {
		c.t.Fatalf("%s: presence.changed %+v: last_seen_at only when offline", c.name, p)
	}
	return p
}

// close закрывает соединение (вкладку).
func (c *presenceConn) close() {
	_ = c.ws.Close(websocket.StatusNormalClosure, "")
}

// wantStatuses сверяет снимок: online по user_id.
func wantStatuses(t *testing.T, who string, got []wsdto.PresenceUser, want map[int64]bool) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: snapshot %+v, want %v", who, got, want)
	}
	for _, u := range got {
		online, ok := want[u.UserID]
		if !ok || u.Online != online {
			t.Fatalf("%s: snapshot %+v, want %v", who, got, want)
		}
	}
}

// TestPresence_EndToEnd — присутствие на настоящем сервере (хаб, сервисы,
// PostgreSQL), собранном как в app: снимок после ready, вход и выход с паузой,
// перезагрузка внутри паузы, два устройства, правило видимости (нет общего
// чата, пустой личный чат, удаление из группы), last_seen_at после остановки и
// отсутствие присутствия в REST.
func TestPresence_EndToEnd(t *testing.T) {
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
	presenceRepo := postgres.NewPresenceRepo(pool)
	presenceSvc, err := presenceuc.NewService(presenceuc.Deps{
		Contacts: presenceRepo, LastSeen: presenceRepo, Events: hub,
	}, presenceuc.Config{Grace: presenceGrace})
	if err != nil {
		t.Fatal(err)
	}
	hub.OnConnect(func(ctx context.Context, c ws.Client) { presenceSvc.Connected(ctx, c.UserID, c.ConnID) })
	hub.OnDisconnect(func(ctx context.Context, c ws.Client) {
		if c.Guest == nil {
			presenceSvc.Disconnected(ctx, c.UserID)
		}
	})
	chatSvc, err := chatuc.NewService(chatuc.Deps{
		Chats: postgres.NewChatRepo(pool), Members: postgres.NewChatMemberRepo(pool),
		Messages: postgres.NewChatMessageRepo(pool), Reactions: postgres.NewChatReactionRepo(pool),
		Tx: postgres.NewTransactor(pool), Events: hub, Presence: presenceSvc,
	})
	if err != nil {
		t.Fatal(err)
	}

	addr := freeAddr(t)
	host, port, _ := net.SplitHostPort(addr)
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, DefaultTimeouts(wsTestShutdownTimeout), 0, health.New(),
		hub.Shutdown, presenceSvc.Stop)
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
	stopServer := func() {
		stop()
		select {
		case <-runDone:
		case <-time.After(wsTestShutdownTimeout + time.Second):
			t.Fatal("server did not stop")
		}
	}
	t.Cleanup(stop)
	waitHealthy(ctx, t, "http://"+addr+"/healthz", runErr)

	annaU := presenceLogin(ctx, t, addr, ids["anna"], "anna")
	borisU := presenceLogin(ctx, t, addr, ids["boris"], "boris")
	veraU := presenceLogin(ctx, t, addr, ids["vera"], "vera")
	glebU := presenceLogin(ctx, t, addr, ids["gleb"], "gleb")

	// ---------- без общих чатов: пустой снимок, никому ничего ----------
	anna, snap := open(ctx, t, addr, annaU)
	wantStatuses(t, "anna", snap, nil)

	// Пустой личный чат статус не раскрывает.
	var direct dto.Chat
	anna.api(http.MethodPost, "/api/chats/direct", map[string]any{"user_id": borisU.id}, 201, schemaChat, &direct)
	anna.expect(wsdto.TypeChatCreated, nil)
	boris, snap := open(ctx, t, addr, borisU)
	wantStatuses(t, "boris", snap, nil)
	anna.quiet()

	// ---------- первое сообщение: свежий снимок у обоих ----------
	anna.api(http.MethodPost, fmt.Sprintf("/api/chats/%d/messages", direct.Id),
		map[string]any{"client_id": "3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11", "text": "Привет!"}, 201, schemaMessage, nil)
	boris.expect(wsdto.TypeChatCreated, nil)
	for _, c := range []*presenceConn{anna, boris} {
		c.expect(wsdto.TypeMessageNew, nil)
		c.expect(wsdto.TypeChatRead, nil)
	}
	wantStatuses(t, "anna", anna.snapshot(), map[int64]bool{borisU.id: true})
	wantStatuses(t, "boris", boris.snapshot(), map[int64]bool{annaU.id: true})

	// Посторонний: пустой снимок, остальные о нём не узнают.
	gleb, snap := open(ctx, t, addr, glebU)
	wantStatuses(t, "gleb", snap, nil)
	anna.quiet()
	boris.quiet()

	// ---------- группа: вход Веры виден участникам ----------
	vera, snap := open(ctx, t, addr, veraU)
	wantStatuses(t, "vera", snap, nil)
	var group dto.Chat
	anna.api(http.MethodPost, "/api/chats/group", map[string]any{"title": "Поход", "member_ids": []int64{borisU.id, veraU.id}}, 201, schemaChat, &group)
	for _, c := range []*presenceConn{anna, boris, vera} {
		c.expect(wsdto.TypeChatCreated, nil)
	}
	wantStatuses(t, "anna", anna.snapshot(), map[int64]bool{borisU.id: true, veraU.id: true})
	wantStatuses(t, "boris", boris.snapshot(), map[int64]bool{annaU.id: true, veraU.id: true})
	wantStatuses(t, "vera", vera.snapshot(), map[int64]bool{annaU.id: true, borisU.id: true})

	// ---------- два устройства ----------
	vera2, snap := open(ctx, t, addr, veraU)
	wantStatuses(t, "vera2", snap, map[int64]bool{annaU.id: true, borisU.id: true})
	anna.quiet() // уже в сети — второго «вошла» нет
	vera2.close()
	time.Sleep(presenceGrace + 200*time.Millisecond)
	anna.quiet() // одно устройство ещё открыто
	boris.quiet()

	vera.close()
	anna.quiet() // пауза ещё идёт
	var veraLeft wsdto.PresenceUser
	for _, c := range []*presenceConn{anna, boris} {
		veraLeft = c.changed(veraU.id, false)
	}
	gleb.quiet()

	// ---------- перезагрузка внутри паузы: ни одного события ----------
	boris.close()
	time.Sleep(100 * time.Millisecond)
	boris, snap = open(ctx, t, addr, borisU)
	if len(snap) != 2 {
		t.Fatalf("boris after reload: snapshot %+v", snap)
	}
	for _, u := range snap {
		switch u.UserID {
		case annaU.id:
			if !u.Online {
				t.Fatalf("boris: anna offline in %+v", snap)
			}
		case veraU.id:
			if u.Online || u.LastSeenAt == nil || veraLeft.LastSeenAt == nil || !u.LastSeenAt.Equal(*veraLeft.LastSeenAt) {
				t.Fatalf("boris: vera %+v, want offline at %v", u, veraLeft.LastSeenAt)
			}
		default:
			t.Fatalf("boris: unexpected %+v", u)
		}
	}
	time.Sleep(presenceGrace)
	anna.quiet()

	// ---------- удаление из группы: статус пропадает из снимка ----------
	vera, snap = open(ctx, t, addr, veraU)
	wantStatuses(t, "vera back", snap, map[int64]bool{annaU.id: true, borisU.id: true})
	anna.changed(veraU.id, true)
	boris.changed(veraU.id, true)

	anna.api(http.MethodDelete, fmt.Sprintf("/api/chats/%d/members/%d", group.Id, veraU.id), nil, 204, "", nil)
	vera.expect(wsdto.TypeChatRemoved, nil)
	wantStatuses(t, "vera removed", vera.snapshot(), nil)
	for _, c := range []*presenceConn{anna, boris} {
		c.expect(wsdto.TypeMessageNew, nil)
		c.expect(wsdto.TypeChatUpdated, nil)
	}
	wantStatuses(t, "anna", anna.snapshot(), map[int64]bool{borisU.id: true})
	wantStatuses(t, "boris", boris.snapshot(), map[int64]bool{annaU.id: true})
	// Выход Веры теперь никому не виден.
	vera.close()
	time.Sleep(presenceGrace + 200*time.Millisecond)
	anna.quiet()
	boris.quiet()

	// ---------- REST присутствия не раскрывает ----------
	for _, path := range []string{
		"/api/users?q=bo",
		fmt.Sprintf("/api/users?ids=%d,%d", borisU.id, veraU.id),
		"/api/chats",
		fmt.Sprintf("/api/chats/%d", direct.Id),
		fmt.Sprintf("/api/chats/%d/members", group.Id),
		"/api/me",
	} {
		var raw json.RawMessage
		anna.api(http.MethodGet, path, nil, 200, "", &raw)
		for _, word := range []string{"online", "last_seen", "presence"} {
			if bytes.Contains(raw, []byte(word)) {
				t.Errorf("GET %s exposes %q: %s", path, word, raw)
			}
		}
	}

	// ---------- остановка: last_seen_at записан, «вышел» не рассылается ----------
	var before time.Time
	if err := pool.Raw().QueryRow(ctx, `SELECT now()`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	stopServer()
	rows, err := pool.Raw().Query(ctx, `SELECT id, last_seen_at FROM users ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[int64]*time.Time{}
	for rows.Next() {
		var (
			id int64
			at *time.Time
		)
		if err := rows.Scan(&id, &at); err != nil {
			t.Fatal(err)
		}
		seen[id] = at
	}
	for _, login := range []string{"anna", "boris", "gleb"} {
		if at := seen[ids[login]]; at == nil || at.Before(before.Add(-time.Second)) {
			t.Errorf("%s last_seen_at %v, want written at shutdown (after %v)", login, at, before)
		}
	}
	if at := seen[ids["vera"]]; at == nil || !at.Before(before) {
		t.Errorf("vera last_seen_at %v, want her own exit before %v", at, before)
	}
	// Соединения закрылись с 1001, кадров presence.changed перед этим не было.
	for _, c := range []*presenceConn{anna, boris, gleb} {
		for data := range c.frames {
			t.Errorf("%s: frame during shutdown %s", c.name, data)
		}
	}
}
