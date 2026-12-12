package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
	transporthttp "github.com/arrowwhi/messenger-stream/internal/transport/http"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
)

// Отчёт /ready виден снаружи: при недоступной базе в нём не должно быть ни
// DSN, ни имени пользователя, ни хоста — только обезличенная причина.
func TestReady_DoesNotLeakDatabaseDetails(t *testing.T) {
	const dbErr = `failed to connect to user=stream database=stream host=db.internal port=5432: ` +
		`postgres://stream:topsecret@db.internal:5432/stream: dial error`

	checks := health.New()
	checks.Register("postgres", readinessCheck("postgres", func(context.Context) error {
		return errors.New(dbErr)
	}))

	srv, err := transporthttp.NewServer(config.HTTP{Host: "127.0.0.1", Port: "0"}, transporthttp.DefaultTimeouts(time.Second), 0, checks)
	if err != nil {
		t.Fatal(err)
	}
	transporthttp.RegisterRoutes(srv.Router(), transporthttp.RouterDeps{
		SPA: handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte("<html></html>")}}),
	})

	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/ready", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", rec.Code)
	}
	body := rec.Body.String()
	for _, secret := range []string{"stream", "topsecret", "db.internal", "5432", "postgres://"} {
		if strings.Contains(body, secret) {
			t.Errorf("/ready body leaks %q: %s", secret, body)
		}
	}
	if !strings.Contains(body, "unavailable") {
		t.Errorf("/ready body has no reason: %s", body)
	}
}

func TestReadinessCheck_PassesThroughSuccess(t *testing.T) {
	if err := readinessCheck("x", func(context.Context) error { return nil })(context.Background()); err != nil {
		t.Errorf("readinessCheck(ok) = %v", err)
	}
}

type countingCleaner struct {
	calls atomic.Int32
	err   error
}

func (c *countingCleaner) DeleteExpiredSessions(context.Context) (int64, error) {
	c.calls.Add(1)
	return 1, c.err
}

func TestRunSessionCleanup_RunsAndStops(t *testing.T) {
	for _, cleanErr := range []error{nil, errors.New("db is down")} {
		c := &countingCleaner{err: cleanErr}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			runSessionCleanup(ctx, c, time.Millisecond)
			close(done)
		}()

		deadline := time.After(5 * time.Second)
		for c.calls.Load() < 3 {
			select {
			case <-deadline:
				t.Fatal("cleanup did not repeat")
			case <-time.After(time.Millisecond):
			}
		}
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("cleanup did not stop on context cancel")
		}
	}
}

type countingGuestCleaner struct{ calls atomic.Int32 }

func (c *countingGuestCleaner) Cleanup(context.Context) int {
	c.calls.Add(1)
	return 1
}

func TestRunGuestCleanup_RunsAndStops(t *testing.T) {
	c := &countingGuestCleaner{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runGuestCleanup(ctx, c, time.Millisecond)
		close(done)
	}()

	deadline := time.After(5 * time.Second)
	for c.calls.Load() < 3 {
		select {
		case <-deadline:
			t.Fatal("guest cleanup did not repeat")
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("guest cleanup did not stop on context cancel")
	}
}
