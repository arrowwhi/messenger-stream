package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Тесты поднимают httptest-сервер на loopback: апгрейд требует настоящего
// соединения, ResponseRecorder его не умеет.

const testTimeout = 10 * time.Second

func startEcho(t *testing.T, cfg EchoConfig) (*Echo, string) {
	t.Helper()

	e := NewEcho(cfg)
	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)

	return e, "ws" + strings.TrimPrefix(srv.URL, "http")
}

func dial(ctx context.Context, t *testing.T, url string) *websocket.Conn {
	t.Helper()

	c, resp, err := websocket.Dial(ctx, url, nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })

	return c
}

// roundTrip отправляет сообщение и ждёт эхо — так тест знает, что
// обработчик уже учёл соединение.
func roundTrip(ctx context.Context, t *testing.T, c *websocket.Conn) {
	t.Helper()

	if err := c.Write(ctx, websocket.MessageText, []byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, data, err := c.Read(ctx); err != nil || string(data) != "ping" {
		t.Fatalf("echo: %q, %v", data, err)
	}
}

func TestEcho_ShutdownRespectsDeadlineWithSilentClient(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	e, url := startEcho(t, EchoConfig{})
	c := dial(ctx, t, url)
	roundTrip(ctx, t, c)
	// Дальше клиент не читает: на кадр закрытия сервера он не ответит.

	const deadline = 300 * time.Millisecond
	shutdownCtx, cancelShutdown := context.WithTimeout(ctx, deadline)
	defer cancelShutdown()

	start := time.Now()
	err := e.Shutdown(shutdownCtx)
	took := time.Since(start)

	if err == nil {
		t.Error("Shutdown with a silent client: want error")
	}
	if took > deadline+500*time.Millisecond {
		t.Errorf("Shutdown took %s, want about %s", took, deadline)
	}

	// Обработчик выходит вскоре после отмены контекста соединения.
	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("handler did not exit after Shutdown deadline")
	}
}

func TestEcho_ShutdownClosesWithGoingAwayAndRejectsNew(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	e, url := startEcho(t, EchoConfig{})
	c := dial(ctx, t, url)
	roundTrip(ctx, t, c)

	readErr := make(chan error, 1)
	go func() {
		_, _, err := c.Read(ctx)
		readErr <- err
	}()

	if err := e.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if code := websocket.CloseStatus(<-readErr); code != websocket.StatusGoingAway {
		t.Errorf("close status %d, want %d", code, websocket.StatusGoingAway)
	}

	_, resp, err := websocket.Dial(ctx, url, nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("dial after Shutdown: resp %v, err %v; want 503", resp, err)
	}
}

func TestEcho_MaxConns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	_, url := startEcho(t, EchoConfig{MaxConns: 1})
	first := dial(ctx, t, url)
	roundTrip(ctx, t, first)

	_, resp, err := websocket.Dial(ctx, url, nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("second dial over limit: resp %v, err %v; want 503", resp, err)
	}

	// Место освобождается, когда первое соединение закрыто.
	if err := first.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatalf("close first: %v", err)
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		c, resp, err := websocket.Dial(ctx, url, nil)
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		if err == nil {
			_ = c.CloseNow()
			return
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatalf("slot was not released: %v", err)
		}
	}
}

func TestEcho_IdleTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()

	const idle = 200 * time.Millisecond
	_, url := startEcho(t, EchoConfig{IdleTimeout: idle})
	c := dial(ctx, t, url)

	roundTrip(ctx, t, c)

	start := time.Now()
	_, _, err := c.Read(ctx)
	if code := websocket.CloseStatus(err); code != websocket.StatusPolicyViolation {
		t.Fatalf("close status %d (err %v), want %d", code, err, websocket.StatusPolicyViolation)
	}
	if took := time.Since(start); took < idle/2 {
		t.Errorf("closed after %s, want about %s of silence", took, idle)
	}
}
