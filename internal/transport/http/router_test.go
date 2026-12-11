package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
)

const (
	testIndex = `<!doctype html><html lang="ru"><title>Stream</title></html>`
	// testWSBody — ответ заглушки WS-обработчика в unit-тестах маршрутов.
	testWSBody      = "ws handler"
	testWSGuestBody = "ws guest handler"
)

// newTestHandler собирает настоящий сервер инфраструктуры с маршрутами сервиса
// и возвращает его обработчик — без открытия порта.
func newTestHandler(t *testing.T, dbErr error) http.Handler {
	t.Helper()

	checks := health.New()
	checks.Register("postgres", func(context.Context) error { return dbErr })

	srv, err := NewServer(config.HTTP{Host: "127.0.0.1", Port: "0"}, DefaultTimeouts(time.Second), 0, checks)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	RegisterRoutes(srv.Router(), RouterDeps{
		SPA: handler.NewSPA(fstest.MapFS{
			"index.html":      {Data: []byte(testIndex)},
			"assets/app-1.js": {Data: []byte("1")},
		}),
		WS: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(testWSBody))
		}),
		WSGuest: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(testWSGuestBody))
		}),
	})

	return srv.Handler()
}

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil))
	return rec
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %q", rec.Body.String())
	}
	return body
}

func TestRouter_Healthz(t *testing.T) {
	// Liveness не зависит от базы: падение БД не должно перезапускать процесс.
	rec := get(newTestHandler(t, errors.New("db is down")), "/healthz")

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	if body := decode(t, rec); body["status"] != "ok" {
		t.Errorf("status field %v, want ok", body["status"])
	}
}

func TestRouter_ReadyOK(t *testing.T) {
	rec := get(newTestHandler(t, nil), "/ready")

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	if body := decode(t, rec); body["status"] != "ok" {
		t.Errorf("status field %v, want ok", body["status"])
	}
}

func TestRouter_ReadyFailsWithoutDatabase(t *testing.T) {
	rec := get(newTestHandler(t, errors.New("db is down")), "/ready")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", rec.Code)
	}
	if body := decode(t, rec); body["status"] != "fail" {
		t.Errorf("status field %v, want fail", body["status"])
	}
}

func TestRouter_APINotFoundIsJSON(t *testing.T) {
	h := newTestHandler(t, nil)

	for _, target := range []string{"/api", "/api/", "/api/chats", "/api/v1/unknown/deep"} {
		rec := get(h, target)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", target, rec.Code)
			continue
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("GET %s: Content-Type %q, want JSON", target, ct)
		}
		body := decode(t, rec)
		errObj, _ := body["error"].(map[string]any)
		if errObj["code"] != handler.CodeNotFound {
			t.Errorf("GET %s: body %v", target, body)
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/chats", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("POST /api/chats: status %d, want 404", rec.Code)
	}
}

func TestRouter_SPA(t *testing.T) {
	h := newTestHandler(t, nil)

	for _, target := range []string{"/", "/chats/1", "/g/token"} {
		rec := get(h, target)
		if rec.Code != http.StatusOK || rec.Body.String() != testIndex {
			t.Errorf("GET %s: status %d, body %q; want index.html", target, rec.Code, rec.Body.String())
		}
	}

	if rec := get(h, "/assets/app-1.js"); rec.Code != http.StatusOK || rec.Body.String() != "1" {
		t.Errorf("GET asset: status %d, body %q", rec.Code, rec.Body.String())
	}
}

// wsGet — GET на адрес WebSocket с заданным Origin (пустой — без заголовка).
// Хост запроса httptest — example.com.
func wsGet(h http.Handler, target, origin string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	h.ServeHTTP(rec, req)
	return rec
}

func TestRouter_WSIsNotSPA(t *testing.T) {
	h := newTestHandler(t, nil)

	for target, body := range map[string]string{"/ws": testWSBody, "/ws/guest": testWSGuestBody} {
		if rec := wsGet(h, target, "http://example.com"); rec.Code != http.StatusOK || rec.Body.String() != body {
			t.Errorf("GET %s: status %d, body %q; want WS handler", target, rec.Code, rec.Body.String())
		}

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, target, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: status %d, body %q; want 405", target, rec.Code, rec.Body.String())
		}
	}
}

// Origin проверяется до апгрейда: чужой или отсутствующий — 403 origin_invalid.
func TestRouter_WSRequiresOrigin(t *testing.T) {
	h := newTestHandler(t, nil)

	for _, target := range []string{"/ws", "/ws/guest"} {
		for _, origin := range []string{"", "http://evil.example", "null"} {
			rec := wsGet(h, target, origin)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "origin_invalid") {
				t.Errorf("GET %s with Origin %q: status %d, body %q; want 403 origin_invalid",
					target, origin, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestRouter_AccessLogHasNoBodies(t *testing.T) {
	h := newTestHandler(t, nil)

	out := captureStdout(t, func() {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/auth/login",
			strings.NewReader(`{"login":"ivan","password":"secret-password-123"}`))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(httptest.NewRecorder(), req)
	})

	if !strings.Contains(out, "incoming HTTP request") {
		t.Fatalf("access log record not found in output:\n%s", out)
	}
	if strings.Contains(out, "secret-password-123") || strings.Contains(out, "request_body") {
		t.Errorf("request body leaked into access log:\n%s", out)
	}
	if strings.Contains(out, "response_body") {
		t.Errorf("response body leaked into access log:\n%s", out)
	}
}

// captureStdout перехватывает stdout: глобальный логгер инфраструктуры без
// Init создаётся на каждую запись и пишет в текущий os.Stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	done := make(chan string)
	go func() {
		data, _ := io.ReadAll(r)
		done <- string(data)
	}()

	fn()

	_ = w.Close()
	return <-done
}
