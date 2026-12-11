//go:build integration

package http

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// TestRateLimit_LoginThroughServer поднимает настоящий сервер с PostgreSQL и
// лимитами на управляемых часах: 5 неудачных входов пользователя A с одного
// адреса → 429 с Retry-After (даже с верным паролем); удачный вход
// пользователя B с того же адреса проходит; после паузы A снова входит.
// Адрес клиента — из X-Forwarded-For при TRUSTED_PROXY_HOPS=1, как за
// Traefik; True-Client-IP и левые элементы X-Forwarded-For адрес не меняют.
func TestRateLimit_LoginThroughServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), wsTestOverallTimeout)
	defer cancel()

	pool := startWSTestPostgres(ctx, t)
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
		if _, err := authSvc.CreateUser(ctx, login, login, "", wsTestPassword); err != nil {
			t.Fatalf("create %s: %v", login, err)
		}
	}

	var (
		clockMu sync.Mutex
		now     = time.Now()
	)
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	}
	limits, err := middleware.NewRateLimits(middleware.RateLimitConfig{
		TrustedProxyHops: 1, MaxKeys: 1000, MaxUserKeys: 100, Now: clock,
	})
	if err != nil {
		t.Fatal(err)
	}

	addr := freeAddr(t)
	host, port, _ := net.SplitHostPort(addr)
	srv, err := NewServer(config.HTTP{Host: host, Port: port}, DefaultTimeouts(wsTestShutdownTimeout), 0, health.New(),
		limits.Close)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA: handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		WS:  http.NotFoundHandler(),
		API: &APIDeps{Auth: authSvc, RateLimits: limits},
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
	base := "http://" + addr
	waitHealthy(ctx, t, base+"/healthz", runErr)

	// Каждый запрос подделывает True-Client-IP и левый элемент
	// X-Forwarded-For; правый элемент (его дописал бы Traefik) — один и тот же.
	attempt := 0
	// login возвращает статус и Retry-After ответа.
	login := func(who, pass string) (int, string) {
		t.Helper()
		attempt++
		body, _ := json.Marshal(map[string]string{"login": who, "password": pass})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/auth/login", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		fake := "10.9.9." + itoa(int64(attempt))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", base)
		req.Header.Set("True-Client-IP", fake)
		req.Header.Set("X-Forwarded-For", fake+", 203.0.113.50")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("login %s: %v", who, err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("Retry-After")
	}

	for i := range 5 {
		if status, _ := login("anna", "wrong-password"); status != http.StatusUnauthorized {
			t.Fatalf("failed login %d: status %d, want 401", i+1, status)
		}
	}
	status, retryAfter := login("anna", wsTestPassword)
	if status != http.StatusTooManyRequests {
		t.Fatalf("6th login: status %d, want 429", status)
	}
	if retryAfter != "60" {
		t.Errorf("Retry-After %q, want 60", retryAfter)
	}

	if status, _ := login("boris", wsTestPassword); status != http.StatusOK {
		t.Fatalf("boris from the same address: status %d, want 200", status)
	}

	clockMu.Lock()
	now = now.Add(time.Minute)
	clockMu.Unlock()
	if status, _ := login("anna", wsTestPassword); status != http.StatusOK {
		t.Fatalf("anna after the pause: status %d, want 200", status)
	}
}
