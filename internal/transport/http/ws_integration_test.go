//go:build integration

package http

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"
	"github.com/coder/websocket"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws"
	wsdto "github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// Короткие таймауты HTTP: соединение WebSocket должно пережить паузу
// заметно длиннее любого из них.
const (
	wsTestHTTPTimeout     = 300 * time.Millisecond
	wsTestIdlePause       = 1500 * time.Millisecond
	wsTestShutdownTimeout = 3 * time.Second
	wsTestOverallTimeout  = 3 * time.Minute
	wsTestPassword        = "correct-horse-battery"
)

// TestWS_HubThroughServer поднимает настоящий сервер (инфраструктура +
// маршруты + хаб) и PostgreSQL в контейнере и проверяет: вход через REST даёт
// сессию, с её cookie /ws отдаёт ready; typing одного участника общего чата
// доходит до другого; без сессии — закрытие 4401; соединение переживает паузу
// дольше таймаутов HTTP; при штатной остановке — закрытие 1001.
func TestWS_HubThroughServer(t *testing.T) {
	testCtx, cancelTest := context.WithTimeout(context.Background(), wsTestOverallTimeout)
	defer cancelTest()

	// --- база, сервисы ---
	pool := startWSTestPostgres(testCtx, t)
	hasher, err := password.New(password.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	authSvc, err := auth.NewService(auth.Deps{
		Users:    postgres.NewUserRepo(pool),
		Sessions: postgres.NewSessionRepo(pool),
		Invites:  postgres.NewInviteRepo(pool),
		Tx:       postgres.NewTransactor(pool),
		Hasher:   hasher,
	})
	if err != nil {
		t.Fatal(err)
	}
	anna, err := authSvc.CreateUser(testCtx, "anna", "Анна", "", wsTestPassword)
	if err != nil {
		t.Fatalf("create anna: %v", err)
	}
	boris, err := authSvc.CreateUser(testCtx, "boris", "Борис", "", wsTestPassword)
	if err != nil {
		t.Fatalf("create boris: %v", err)
	}
	group, err := postgres.NewChatRepo(pool).CreateGroup(testCtx, anna.ID, "Друзья", []int64{boris.ID})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}

	hub, err := ws.NewHub(ws.Deps{Auth: authSvc, Members: postgres.NewChatMemberRepo(pool)}, ws.HubConfig{})
	if err != nil {
		t.Fatal(err)
	}

	logs := captureLogs(t)

	// --- сервер ---
	addr := freeAddr(t)
	host, port, _ := net.SplitHostPort(addr)
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, Timeouts{
		Read:       wsTestHTTPTimeout,
		ReadHeader: wsTestHTTPTimeout,
		Write:      wsTestHTTPTimeout,
		Idle:       wsTestHTTPTimeout,
		Shutdown:   wsTestShutdownTimeout,
	}, 0, health.New(), hub.Shutdown)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA:     handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		WS:      hub,
		WSGuest: hub.GuestHandler(),
		API:     &APIDeps{Auth: authSvc, WSSessions: hub},
	})

	runCtx, stopServer := context.WithCancel(testCtx)
	runErr := make(chan error, 1)
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		runErr <- srv.Run(runCtx)
	}()
	// При падении теста посередине сервер тоже останавливается до того,
	// как captureLogs вернёт os.Stdout (Cleanup выполняются в обратном порядке).
	t.Cleanup(func() {
		stopServer()
		select {
		case <-runDone:
		case <-time.After(wsTestShutdownTimeout + time.Second):
		}
	})

	base := "http://" + addr
	waitHealthy(testCtx, t, base+"/healthz", runErr)

	// --- вход и ready ---
	annaWS := wsDial(testCtx, t, addr, wsLogin(testCtx, t, base, "anna"))
	borisWS := wsDial(testCtx, t, addr, wsLogin(testCtx, t, base, "boris"))
	for who, c := range map[int64]*websocket.Conn{anna.ID: annaWS, boris.ID: borisWS} {
		var ready wsdto.ReadyPayload
		wsExpect(testCtx, t, c, wsdto.TypeReady, &ready)
		if ready.UserID == nil || *ready.UserID != who || ready.Peer != nil {
			t.Fatalf("ready %+v, want user %d", ready, who)
		}
	}
	logs.waitFor(testCtx, t, "ws connected")

	// --- без сессии: апгрейд и 4401 ---
	stranger := wsDial(testCtx, t, addr, "")
	if _, _, err := stranger.Read(testCtx); websocket.CloseStatus(err) != wsdto.CloseUnauthorized {
		t.Fatalf("without session: %v, want close 4401", err)
	}

	// Без трафика дольше всех таймаутов HTTP: дедлайны сняты при Hijack.
	select {
	case <-time.After(wsTestIdlePause):
	case <-testCtx.Done():
		t.Fatal("test timed out during idle pause")
	}

	// --- typing между участниками общего чата ---
	wsSend(testCtx, t, annaWS, `{"type":"typing","id":"t-1","payload":{"chat_id":`+itoa(group.ID)+`}}`)
	var ack wsdto.AckPayload
	wsExpect(testCtx, t, annaWS, wsdto.TypeAck, &ack)
	if ack.ID != "t-1" {
		t.Errorf("ack id %q, want t-1", ack.ID)
	}
	var typing wsdto.ChatTypingPayload
	wsExpect(testCtx, t, borisWS, wsdto.TypeChatTyping, &typing)
	if typing.ChatID != group.ID || typing.UserID != anna.ID {
		t.Errorf("chat.typing %+v, want chat %d user %d", typing, group.ID, anna.ID)
	}

	// --- остановка: 1001 обоим ---
	readErr := make(chan error, 2)
	for _, c := range []*websocket.Conn{annaWS, borisWS} {
		go func() {
			for {
				if _, _, err := c.Read(testCtx); err != nil {
					readErr <- err
					return
				}
			}
		}()
	}

	stopped := time.Now()
	stopServer()
	select {
	case err := <-runErr:
		if err != nil {
			t.Fatalf("srv.Run returned error: %v", err)
		}
		if took := time.Since(stopped); took > wsTestShutdownTimeout {
			t.Errorf("shutdown took %s, want under %s", took, wsTestShutdownTimeout)
		}
	case <-testCtx.Done():
		t.Fatal("srv.Run did not return after context cancel")
	}
	for range 2 {
		select {
		case err := <-readErr:
			if code := websocket.CloseStatus(err); code != websocket.StatusGoingAway {
				t.Errorf("close status %d (err %v), want 1001", code, err)
			}
		case <-testCtx.Done():
			t.Fatal("client did not receive close frame")
		}
	}

	// Access-лог о /ws пишется после выхода из обработчика; ждём записи обо
	// всех трёх соединениях, чтобы ни одна горутина сервера не писала в лог
	// после возврата os.Stdout.
	logs.waitForCount(testCtx, t, `"path":"/ws"`, 3)
}

// TestWS_SessionRecheck: сброс пароля (как командой администратора — сервис
// напрямую, без хаба) удаляет сессии в базе, и перепроверка хаба закрывает
// открытое соединение пользователя кодом 4401; соединение другого
// пользователя остаётся.
func TestWS_SessionRecheck(t *testing.T) {
	testCtx, cancelTest := context.WithTimeout(context.Background(), wsTestOverallTimeout)
	defer cancelTest()

	pool := startWSTestPostgres(testCtx, t)
	hasher, err := password.New(password.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	authSvc, err := auth.NewService(auth.Deps{
		Users:    postgres.NewUserRepo(pool),
		Sessions: postgres.NewSessionRepo(pool),
		Invites:  postgres.NewInviteRepo(pool),
		Tx:       postgres.NewTransactor(pool),
		Hasher:   hasher,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, login := range []string{"anna", "boris"} {
		if _, err := authSvc.CreateUser(testCtx, login, login, "", wsTestPassword); err != nil {
			t.Fatalf("create %s: %v", login, err)
		}
	}

	hub, err := ws.NewHub(ws.Deps{
		Auth:     authSvc,
		Members:  postgres.NewChatMemberRepo(pool),
		Sessions: authSvc,
	}, ws.HubConfig{SessionCheckInterval: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}

	addr := freeAddr(t)
	host, port, _ := net.SplitHostPort(addr)
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, DefaultTimeouts(wsTestShutdownTimeout), 0, health.New(), hub.Shutdown)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA:     handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		WS:      hub,
		WSGuest: hub.GuestHandler(),
		API:     &APIDeps{Auth: authSvc, WSSessions: hub},
	})

	runCtx, stopServer := context.WithCancel(testCtx)
	runErr := make(chan error, 1)
	runDone := make(chan struct{})
	go func() {
		defer close(runDone)
		runErr <- srv.Run(runCtx)
	}()
	checkDone := make(chan struct{})
	go func() {
		defer close(checkDone)
		hub.RunSessionCheck(runCtx)
	}()
	t.Cleanup(func() {
		stopServer()
		for _, done := range []chan struct{}{runDone, checkDone} {
			select {
			case <-done:
			case <-time.After(wsTestShutdownTimeout + time.Second):
			}
		}
	})

	base := "http://" + addr
	waitHealthy(testCtx, t, base+"/healthz", runErr)

	annaWS := wsDial(testCtx, t, addr, wsLogin(testCtx, t, base, "anna"))
	borisWS := wsDial(testCtx, t, addr, wsLogin(testCtx, t, base, "boris"))
	wsExpect(testCtx, t, annaWS, wsdto.TypeReady, new(json.RawMessage))
	wsExpect(testCtx, t, borisWS, wsdto.TypeReady, new(json.RawMessage))

	// Несколько проходов перепроверки с живыми сессиями ничего не закрывают.
	select {
	case <-time.After(350 * time.Millisecond):
	case <-testCtx.Done():
		t.Fatal("test timed out")
	}
	for _, c := range []*websocket.Conn{annaWS, borisWS} {
		wsSend(testCtx, t, c, `{"type":"ping","payload":{}}`)
		wsExpect(testCtx, t, c, wsdto.TypePong, new(json.RawMessage))
	}

	if _, err := authSvc.ResetPassword(testCtx, "anna", "another-horse-battery"); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	if _, _, err := annaWS.Read(testCtx); websocket.CloseStatus(err) != wsdto.CloseUnauthorized {
		t.Fatalf("after password reset: %v, want close 4401", err)
	}
	wsSend(testCtx, t, borisWS, `{"type":"ping","payload":{}}`)
	wsExpect(testCtx, t, borisWS, wsdto.TypePong, new(json.RawMessage))
}

// startWSTestPostgres поднимает PostgreSQL 17 в контейнере и применяет миграции.
func startWSTestPostgres(ctx context.Context, t *testing.T) *postgres.Pool {
	t.Helper()
	container, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithDatabase("stream"),
		tcpostgres.WithUsername("stream"),
		tcpostgres.WithPassword("stream"),
		testcontainers.WithWaitStrategy(
			// Образ перезапускает сервер после инициализации, поэтому строка
			// о готовности появляется дважды.
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(90*time.Second),
		),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	pool, err := postgres.NewPool(ctx, config.Postgres{DSN: dsn, MaxConns: 4, MinConns: 0})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return pool
}

// wsLogin входит через REST и возвращает токен сессии из Set-Cookie.
func wsLogin(ctx context.Context, t *testing.T, base, login string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"login": login, "password": wsTestPassword})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/auth/login", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("login %s: %v", login, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login %s: status %d", login, resp.StatusCode)
	}
	for _, ck := range resp.Cookies() {
		if ck.Name == middleware.SessionCookieName && ck.Value != "" {
			return ck.Value
		}
	}
	t.Fatalf("login %s: no session cookie", login)
	return ""
}

// wsDial открывает /ws с Origin сервера и cookie сессии (пустой токен — без неё).
func wsDial(ctx context.Context, t *testing.T, addr, token string) *websocket.Conn {
	t.Helper()
	header := http.Header{"Origin": {"http://" + addr}}
	if token != "" {
		header.Set("Cookie", middleware.SessionCookieName+"="+token)
	}
	c, resp, err := websocket.Dial(ctx, "ws://"+addr+"/ws", &websocket.DialOptions{HTTPHeader: header})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("dial /ws: status %d: %v", status, err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func wsSend(ctx context.Context, t *testing.T, c *websocket.Conn, raw string) {
	t.Helper()
	if err := c.Write(ctx, websocket.MessageText, []byte(raw)); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// wsExpect читает кадр, проверяет тип и разбирает нагрузку в out.
func wsExpect(ctx context.Context, t *testing.T, c *websocket.Conn, want wsdto.Type, out any) {
	t.Helper()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read %s: %v", want, err)
	}
	var f struct {
		Type    wsdto.Type      `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("frame %q: %v", data, err)
	}
	if f.Type != want {
		t.Fatalf("frame %s %s, want %s", f.Type, f.Payload, want)
	}
	if err := json.Unmarshal(f.Payload, out); err != nil {
		t.Fatalf("payload %s: %v", f.Payload, err)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// freeAddr возвращает свободный адрес на 127.0.0.1.
func freeAddr(t *testing.T) string {
	t.Helper()

	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	return addr
}

// waitHealthy опрашивает /healthz, пока сервер не начнёт отвечать.
func waitHealthy(ctx context.Context, t *testing.T, url string, runErr <-chan error) {
	t.Helper()

	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()

	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}

		select {
		case err := <-runErr:
			t.Fatalf("server stopped before becoming healthy: %v", err)
		case <-ctx.Done():
			t.Fatal("server did not become healthy")
		case <-tick.C:
		}
	}
}

// logSink копит вывод логгера и умеет ждать появления строки.
type logSink struct {
	mu      sync.Mutex
	buf     strings.Builder
	updated chan struct{} // закрывается и пересоздаётся при каждой записи
}

// captureLogs перенаправляет os.Stdout в pipe на время теста: глобальный
// логгер инфраструктуры без Init создаётся на каждую запись и пишет в текущий
// os.Stdout. Вернуть os.Stdout можно только когда сервер уже не пишет в лог,
// поэтому тест в конце ждёт последние записи (access-лог /ws, отключение).
func captureLogs(t *testing.T) *logSink {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w

	sink := &logSink{updated: make(chan struct{})}
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		chunk := make([]byte, 4096)
		for {
			n, err := r.Read(chunk)
			if n > 0 {
				sink.mu.Lock()
				sink.buf.Write(chunk[:n])
				close(sink.updated)
				sink.updated = make(chan struct{})
				sink.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()

	t.Cleanup(func() {
		os.Stdout = orig
		_ = w.Close()
		<-readDone
		_ = r.Close()
		if t.Failed() {
			t.Logf("captured log:\n%s", sink.String())
		}
	})

	return sink
}

func (s *logSink) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func (s *logSink) waitFor(ctx context.Context, t *testing.T, substr string) {
	t.Helper()
	s.waitForCount(ctx, t, substr, 1)
}

// waitForCount ждёт, пока строка встретится в логе n раз.
func (s *logSink) waitForCount(ctx context.Context, t *testing.T, substr string, n int) {
	t.Helper()

	for {
		s.mu.Lock()
		found := strings.Count(s.buf.String(), substr) >= n
		updated := s.updated
		s.mu.Unlock()
		if found {
			return
		}

		select {
		case <-updated:
		case <-ctx.Done():
			t.Fatalf("log record %q not found: %v", substr, ctx.Err())
		}
	}
}
