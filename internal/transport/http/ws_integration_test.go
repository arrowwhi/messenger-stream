//go:build integration

package http

import (
	"context"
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

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws"
)

// Короткие таймауты HTTP: соединение WebSocket должно пережить паузу
// заметно длиннее любого из них.
const (
	wsTestHTTPTimeout     = 300 * time.Millisecond
	wsTestIdlePause       = 1500 * time.Millisecond
	wsTestShutdownTimeout = 3 * time.Second
	wsTestOverallTimeout  = 15 * time.Second
)

// TestWS_ThroughServer поднимает настоящий сервер (инфраструктура + маршруты
// + временный эхо-обработчик) на свободном порту и проверяет: апгрейд через
// access-лог, эхо, жизнь соединения дольше таймаутов HTTP, запись о
// подключении в логе и закрытие кодом 1001 при штатной остановке.
func TestWS_ThroughServer(t *testing.T) {
	testCtx, cancelTest := context.WithTimeout(context.Background(), wsTestOverallTimeout)
	defer cancelTest()

	logs := captureLogs(t)

	addr := freeAddr(t)
	host, port, _ := net.SplitHostPort(addr)

	echo := ws.NewEcho(ws.EchoConfig{})
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, Timeouts{
		Read:       wsTestHTTPTimeout,
		ReadHeader: wsTestHTTPTimeout,
		Write:      wsTestHTTPTimeout,
		Idle:       wsTestHTTPTimeout,
		Shutdown:   wsTestShutdownTimeout,
	}, health.New(), echo.Shutdown)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA: handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		WS:  echo,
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

	waitHealthy(testCtx, t, "http://"+addr+"/healthz", runErr)

	conn, resp, err := websocket.Dial(testCtx, "ws://"+addr+"/ws", nil)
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
	defer func() { _ = conn.CloseNow() }()

	expectEcho(testCtx, t, conn, "hello")
	logs.waitFor(testCtx, t, "ws connected")

	// Без трафика дольше всех таймаутов HTTP: дедлайны сняты при Hijack.
	idle := time.NewTimer(wsTestIdlePause)
	select {
	case <-idle.C:
	case <-testCtx.Done():
		t.Fatal("test timed out during idle pause")
	}
	expectEcho(testCtx, t, conn, "still alive")

	// Клиент читает, чтобы ответить на кадр закрытия сервера.
	readErr := make(chan error, 1)
	go func() {
		_, _, err := conn.Read(testCtx)
		readErr <- err
	}()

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

	select {
	case err := <-readErr:
		if code := websocket.CloseStatus(err); code != websocket.StatusGoingAway {
			t.Errorf("close status %d (err %v), want %d", code, err, websocket.StatusGoingAway)
		}
	case <-testCtx.Done():
		t.Fatal("client did not receive close frame")
	}

	// Access-лог о /ws пишется после выхода из обработчика; ждём его, чтобы
	// ни одна горутина сервера не писала в лог после возврата os.Stdout.
	logs.waitFor(testCtx, t, `"path":"/ws"`)
}

func expectEcho(ctx context.Context, t *testing.T, conn *websocket.Conn, msg string) {
	t.Helper()

	if err := conn.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("write %q: %v", msg, err)
	}
	typ, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read echo of %q: %v", msg, err)
	}
	if typ != websocket.MessageText || string(data) != msg {
		t.Fatalf("echo: type %v, data %q; want text %q", typ, data, msg)
	}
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
// поэтому тест в конце ждёт последнюю запись (access-лог /ws).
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

	for {
		s.mu.Lock()
		found := strings.Contains(s.buf.String(), substr)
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
