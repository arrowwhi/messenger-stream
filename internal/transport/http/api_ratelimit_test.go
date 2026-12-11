package http

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

func newLimitsForAPI(t *testing.T, now func() time.Time) *middleware.RateLimits {
	t.Helper()
	l, err := middleware.NewRateLimits(middleware.RateLimitConfig{
		TrustedProxyHops: 0, MaxKeys: 1000, MaxUserKeys: 100, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close(context.Background()) })
	return l
}

// Вход через API: 5 неверных паролей → 429 с Retry-After даже с верным
// паролем, и пароль при блокировке не проверяется; 400 не считается.
func TestAPI_LoginRateLimited(t *testing.T) {
	var calls atomic.Int32
	f := &fakeAuth{login: func(login, password string) (auth.Authenticated, error) {
		calls.Add(1)
		if login == "anna" && password == "correct-horse" {
			return auth.Authenticated{User: annaU, Token: "new-token"}, nil
		}
		return auth.Authenticated{}, user.ErrInvalidCredentials
	}}
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h := newAPIHandler(t, f, APIDeps{RateLimits: newLimitsForAPI(t, func() time.Time { return now })})
	login := func(body string) call {
		return call{method: http.MethodPost, target: "/api/auth/login", body: body}
	}

	// Кривое тело — 400, неудачей не считается.
	for range 5 {
		expectError(t, do(h, login(`{"login":`)), http.StatusBadRequest, "bad_request")
	}
	for range 5 {
		expectError(t, do(h, login(`{"login":"Anna","password":"wrong-pass"}`)), http.StatusUnauthorized, "invalid_credentials")
	}
	before := calls.Load()
	rec := do(h, login(`{"login":"anna","password":"correct-horse"}`))
	errObj := expectError(t, rec, http.StatusTooManyRequests, "rate_limited")
	if rec.Header().Get("Retry-After") != "60" || errObj["retry_after"] != float64(60) {
		t.Errorf("Retry-After %q, retry_after %v; want 60", rec.Header().Get("Retry-After"), errObj["retry_after"])
	}
	if errObj["message"] != "Слишком много попыток. Попробуйте через 1 мин." {
		t.Errorf("message %v", errObj["message"])
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Error("429 sets a cookie")
	}
	if calls.Load() != before {
		t.Error("password checked while blocked")
	}

	// Другой логин с того же адреса не заблокирован.
	f.login = func(string, string) (auth.Authenticated, error) {
		return auth.Authenticated{User: mashaU, Token: "t"}, nil
	}
	if rec := do(h, login(`{"login":"masha","password":"whatever-1"}`)); rec.Code != http.StatusOK {
		t.Fatalf("other login: %d %s", rec.Code, rec.Body.String())
	}
}

// Параллельная пачка неверных входов: до проверки пароля доходит не больше
// 5 запросов, остальные — 429.
func TestAPI_LoginParallelBurst(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	f := &fakeAuth{login: func(string, string) (auth.Authenticated, error) {
		calls.Add(1)
		<-release // все прошедшие держат «bcrypt», пока остальные проверяются
		return auth.Authenticated{}, user.ErrInvalidCredentials
	}}
	h := newAPIHandler(t, f, APIDeps{RateLimits: newLimitsForAPI(t, nil)})
	const n = 20
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			codes <- do(h, call{
				method: http.MethodPost, target: "/api/auth/login",
				body: `{"login":"anna","password":"wrong-pass"}`,
			}).Code
		})
	}
	// Ждём, пока все отказы уйдут, затем отпускаем «bcrypt».
	limited := 0
	for limited < n-5 {
		if <-codes == http.StatusTooManyRequests {
			limited++
		}
	}
	close(release)
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != http.StatusUnauthorized {
			t.Errorf("held request: status %d, want 401", code)
		}
	}
	if got := calls.Load(); got != 5 {
		t.Fatalf("password checked %d times, want 5", got)
	}
}

// Перебор кодов инвайтов: 10 неверных кодов в превью и регистрации → 429 и в
// превью, и в регистрации; ошибки полей (422) не считаются.
func TestAPI_InviteCodesRateLimited(t *testing.T) {
	f := &fakeAuth{
		invitePreview: func(string) (string, error) { return "", user.ErrInviteInvalid },
		register: func(in auth.RegisterInput) (auth.Authenticated, error) {
			if in.Login == "bad" {
				return auth.Authenticated{}, user.Fields(map[string]error{"login": field.ErrTooShort})
			}
			// Использованный и отозванный инвайт usecase тоже отдаёт как
			// ErrInviteInvalid.
			return auth.Authenticated{}, user.ErrInviteInvalid
		},
	}
	h := newAPIHandler(t, f, APIDeps{RateLimits: newLimitsForAPI(t, nil)})
	reg := func(login string) call {
		return call{
			method: http.MethodPost, target: "/api/auth/register",
			body: `{"invite_code":"aW52aXRlQ29kZTAwMDAx","name":"Маша","login":"` + login + `","password":"correct-horse"}`,
		}
	}
	preview := call{method: http.MethodGet, target: "/api/invites/by-code/aW52aXRlQ29kZTAwMDAx"}

	// Регистрация ещё и ограничена 10 попытками в час, поэтому её здесь
	// меньше: 1 ошибка полей + 4 неверных кода + 6 неверных кодов в превью.
	expectError(t, do(h, reg("bad")), http.StatusUnprocessableEntity, "validation_failed")
	for range 4 {
		expectError(t, do(h, reg("masha")), http.StatusNotFound, "invite_invalid")
	}
	for range 6 {
		expectError(t, do(h, preview), http.StatusNotFound, "invite_invalid")
	}
	expectError(t, do(h, preview), http.StatusTooManyRequests, "rate_limited")
	rec := do(h, reg("masha"))
	expectError(t, rec, http.StatusTooManyRequests, "rate_limited")
	if rec.Header().Get("Retry-After") != "600" {
		t.Errorf("Retry-After %q, want 600", rec.Header().Get("Retry-After"))
	}
}

// Неизвестные пути /api считаются в потолок анонимных запросов.
func TestAPI_UnknownPathsRateLimited(t *testing.T) {
	h := newAPIHandler(t, &fakeAuth{}, APIDeps{RateLimits: newLimitsForAPI(t, nil)})
	for range 30 {
		expectError(t, do(h, call{method: http.MethodGet, target: "/api/wp-json/x"}), http.StatusNotFound, "not_found")
	}
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/wp-json/x"}), http.StatusTooManyRequests, "rate_limited")
	// Пользователь с сессией работает дальше.
	if rec := do(h, call{method: http.MethodGet, target: "/api/me", token: goodToken}); rec.Code != http.StatusOK {
		t.Fatalf("getMe with session: %d", rec.Code)
	}
}
