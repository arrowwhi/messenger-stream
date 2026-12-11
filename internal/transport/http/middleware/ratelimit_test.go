package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// testClock — управляемые часы лимитов.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func newTestLimits(t *testing.T, hops int) (*RateLimits, *testClock) {
	t.Helper()
	c := &testClock{now: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)}
	l, err := NewRateLimits(RateLimitConfig{TrustedProxyHops: hops, MaxKeys: 1000, MaxUserKeys: 100, Now: c.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := l.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return l, c
}

func addrCtx(addr string) context.Context {
	return WithClientAddr(context.Background(), addr)
}

// wantLimited проверяет, что err — отказ лимита policy с паузой want.
func wantLimited(t *testing.T, err error, policy string, want time.Duration) {
	t.Helper()
	var rl *RateLimitedError
	if !errors.As(err, &rl) {
		t.Fatalf("err = %v, want RateLimitedError(%s)", err, policy)
	}
	if rl.Policy != policy || rl.RetryAfter != want {
		t.Fatalf("limited by %s for %s, want %s for %s", rl.Policy, rl.RetryAfter, policy, want)
	}
}

// loginAllowed — пробная попытка: проверка без учёта (резерв снимается).
func loginAllowed(l *RateLimits, ctx context.Context, login string) error {
	a, err := l.BeginLogin(ctx, login)
	if err == nil {
		a.Abort()
	}
	return err
}

// loginFailed — попытка с неверным паролем (если не заблокирована).
func loginFailed(l *RateLimits, ctx context.Context, login string) {
	if a, err := l.BeginLogin(ctx, login); err == nil {
		a.Failed()
	}
}

// loginSucceeded — удачная попытка (если не заблокирована).
func loginSucceeded(l *RateLimits, ctx context.Context, login string) {
	if a, err := l.BeginLogin(ctx, login); err == nil {
		a.Succeeded()
	}
}

// --- таблицы против контракта ---

func TestRateLimitTablesMatchContract(t *testing.T) {
	all := contractOperations(t, func(*[]map[string]any) bool { return true })
	public := operationList(PublicOperations)
	for _, table := range []struct {
		name   string
		limits []OperationLimit
		public bool
	}{
		{"UserOperationLimits", UserOperationLimits, false},
		{"AddressOperationLimits", AddressOperationLimits, true},
	} {
		for _, op := range table.limits {
			line := op.ID + " " + op.Method + " " + op.Path
			if !slices.Contains(all, line) {
				t.Errorf("%s: %q not in api/openapi.yaml", table.name, line)
			}
			if slices.Contains(public, line) != table.public {
				t.Errorf("%s: %q public = %v, want %v", table.name, line, !table.public, table.public)
			}
			if _, ok := rates[op.Policy]; !ok {
				t.Errorf("%s: %s has no rate for policy %q", table.name, op.ID, op.Policy)
			}
			if userPolicies[op.Policy] == table.public {
				t.Errorf("%s: %s policy %q keyed by the wrong store", table.name, op.ID, op.Policy)
			}
		}
	}
}

// --- вход ---

func TestLogin_PairBlocks(t *testing.T) {
	l, c := newTestLimits(t, 1)
	ctx := addrCtx("203.0.113.7")

	for i := range 5 {
		if err := loginAllowed(l, ctx, "anna"); err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		loginFailed(l, ctx, "anna")
	}
	wantLimited(t, loginAllowed(l, ctx, "anna"), PolicyLogin, time.Minute)
	// Регистр и крайние пробелы — тот же логин.
	wantLimited(t, loginAllowed(l, ctx, " ANNA "), PolicyLogin, time.Minute)
	// Тот же логин с другого адреса и другой логин с того же — свободны.
	if err := loginAllowed(l, addrCtx("198.51.100.1"), "anna"); err != nil {
		t.Fatalf("other address blocked: %v", err)
	}
	if err := loginAllowed(l, ctx, "boris"); err != nil {
		t.Fatalf("other login blocked: %v", err)
	}
	c.Advance(time.Minute)
	if err := loginAllowed(l, ctx, "anna"); err != nil {
		t.Fatalf("still blocked after the pause: %v", err)
	}
}

func TestLogin_PairSeriesReachesCap(t *testing.T) {
	l, c := newTestLimits(t, 1)
	// Пауза ровно на блокировку: серия не прерывается, 1→2→4→8→15→15 минут.
	ctx := addrCtx("203.0.113.7")
	for _, want := range []time.Duration{1, 2, 4, 8, 15, 15} {
		for range 5 {
			loginFailed(l, ctx, "anna")
		}
		wantLimited(t, loginAllowed(l, ctx, "anna"), PolicyLogin, want*time.Minute)
		c.Advance(want * time.Minute)
	}
}

// Параллельная пачка попыток: до проверки пароля доходит не больше порога,
// хотя ни одна ещё не сообщила о неудаче.
func TestLogin_ParallelAttemptsReserveBeforeBcrypt(t *testing.T) {
	l, _ := newTestLimits(t, 1)
	ctx := addrCtx("203.0.113.7")
	const n = 30
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		attempts []LoginAttempt
		start    = make(chan struct{})
	)
	for range n {
		wg.Go(func() {
			<-start
			a, err := l.BeginLogin(ctx, "anna")
			if err != nil {
				wantLimited(t, err, PolicyLogin, time.Minute)
				return
			}
			mu.Lock()
			attempts = append(attempts, a)
			mu.Unlock()
		})
	}
	close(start)
	wg.Wait()
	if len(attempts) != 5 {
		t.Fatalf("%d of %d parallel attempts reached the password check, want 5", len(attempts), n)
	}
	for _, a := range attempts {
		a.Failed()
	}
	wantLimited(t, loginAllowed(l, ctx, "anna"), PolicyLogin, time.Minute)
}

// Ошибка, не связанная с паролем, снимает резерв — в том числе блокировку,
// которую начал её резерв.
func TestLogin_AbortReleasesReservation(t *testing.T) {
	l, _ := newTestLimits(t, 1)
	ctx := addrCtx("203.0.113.7")
	for range 4 {
		loginFailed(l, ctx, "anna")
	}
	for range 10 {
		a, err := l.BeginLogin(ctx, "anna")
		if err != nil {
			t.Fatalf("aborted attempts counted: %v", err)
		}
		a.Abort()
	}
	loginFailed(l, ctx, "anna")
	wantLimited(t, loginAllowed(l, ctx, "anna"), PolicyLogin, time.Minute)
}

func TestLogin_SuccessResetsPair(t *testing.T) {
	l, _ := newTestLimits(t, 1)
	ctx := addrCtx("203.0.113.7")
	for range 4 {
		loginFailed(l, ctx, "anna")
	}
	loginSucceeded(l, ctx, "anna")
	for range 4 {
		loginFailed(l, ctx, "anna")
	}
	if err := loginAllowed(l, ctx, "anna"); err != nil {
		t.Fatalf("success did not reset the pair counter: %v", err)
	}
}

func TestLogin_AddressAcrossLogins(t *testing.T) {
	l, _ := newTestLimits(t, 1)
	ctx := addrCtx("203.0.113.7")
	// 30 неудач по 2 на логин: счётчик пары не срабатывает.
	for i := range 30 {
		login := "user" + strconv.Itoa(i/2)
		if err := loginAllowed(l, ctx, login); err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		loginFailed(l, ctx, login)
	}
	wantLimited(t, loginAllowed(l, ctx, "fresh"), PolicyLoginAddress, 15*time.Minute)
	// Удачный вход с адреса блокировку адреса не снимает.
	loginSucceeded(l, ctx, "fresh")
	wantLimited(t, loginAllowed(l, ctx, "fresh"), PolicyLoginAddress, 15*time.Minute)
	if err := loginAllowed(l, addrCtx("198.51.100.1"), "fresh"); err != nil {
		t.Fatalf("other address blocked: %v", err)
	}
}

func TestLogin_AccountSparesFamiliarAddress(t *testing.T) {
	l, _ := newTestLimits(t, 1)
	home := addrCtx("203.0.113.7")
	loginSucceeded(l, home, "anna")

	// 50 неудач с 50 разных адресов: каждый адрес — одна неудача.
	for i := range 50 {
		loginFailed(l, addrCtx("198.51.100."+strconv.Itoa(i+1)), "anna")
	}
	wantLimited(t, loginAllowed(l, addrCtx("192.0.2.1"), "anna"), PolicyLoginAccount, 15*time.Minute)
	wantLimited(t, loginAllowed(l, addrCtx("192.0.2.1"), "Anna"), PolicyLoginAccount, 15*time.Minute)
	if err := loginAllowed(l, home, "anna"); err != nil {
		t.Fatalf("familiar address blocked: %v", err)
	}
	if err := loginAllowed(l, addrCtx("192.0.2.1"), "boris"); err != nil {
		t.Fatalf("other login blocked: %v", err)
	}
}

func TestLogin_SameForUnknownLogins(t *testing.T) {
	l, _ := newTestLimits(t, 1)
	ctx := addrCtx("203.0.113.7")
	long := strings.Repeat("x", 10_000)
	for range 5 {
		loginFailed(l, ctx, long)
	}
	wantLimited(t, loginAllowed(l, ctx, long), PolicyLogin, time.Minute)
	if k := loginKey(long); len(k) > maxLoginKeyLen+1 {
		t.Errorf("long login key has %d bytes", len(k))
	}
	if loginKey(" AnNa\t") != "anna" {
		t.Errorf("loginKey does not normalize: %q", loginKey(" AnNa\t"))
	}
}

// --- инвайты ---

func TestInvite_FailuresBlockAddress(t *testing.T) {
	l, c := newTestLimits(t, 1)
	ctx := addrCtx("203.0.113.7")
	for i := range 10 {
		if err := l.InviteAllowed(ctx); err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		l.InviteFailed(ctx)
	}
	wantLimited(t, l.InviteAllowed(ctx), PolicyInviteCode, 10*time.Minute)
	if err := l.InviteAllowed(addrCtx("198.51.100.1")); err != nil {
		t.Fatalf("other address blocked: %v", err)
	}
	c.Advance(10 * time.Minute)
	for range 10 {
		l.InviteFailed(ctx)
	}
	wantLimited(t, l.InviteAllowed(ctx), PolicyInviteCode, 20*time.Minute)
}

// --- выключенные лимиты ---

func TestRateLimits_NilIsNoop(t *testing.T) {
	var l *RateLimits
	ctx := addrCtx("203.0.113.7")
	for range 100 {
		loginFailed(l, ctx, "anna")
		l.InviteFailed(ctx)
	}
	if loginAllowed(l, ctx, "anna") != nil || l.InviteAllowed(ctx) != nil {
		t.Fatal("nil limits block")
	}
	loginSucceeded(l, ctx, "anna")
	if err := l.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := okHandler()
	r := testRequest(http.MethodPost, "/api/x", "")
	for _, mw := range []func(http.Handler) http.Handler{l.Guard, l.PerUser, l.NotFound} {
		rec := httptest.NewRecorder()
		mw(h).ServeHTTP(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("nil middleware: status %d", rec.Code)
		}
	}
}

func TestNewRateLimits_Invalid(t *testing.T) {
	for _, cfg := range []RateLimitConfig{
		{TrustedProxyHops: -1, MaxKeys: 1, MaxUserKeys: 1},
		{MaxKeys: 0, MaxUserKeys: 1},
		{MaxKeys: 1, MaxUserKeys: 0},
	} {
		if _, err := NewRateLimits(cfg); err == nil {
			t.Errorf("NewRateLimits(%+v) = nil error", cfg)
		}
	}
}

// --- HTTP ---

const limitsToken = "valid-session"

// limitsAuth — сессия по токену limitsToken (пользователь id 1) или
// «boris-session» (id 2).
type limitsAuth struct{}

func (limitsAuth) Authenticate(_ context.Context, token string) (auth.Principal, bool, error) {
	switch token {
	case limitsToken:
		return auth.Principal{User: user.User{ID: 1}, Session: user.Session{ID: 10, UserID: 1}}, false, nil
	case "boris-session":
		return auth.Principal{User: user.User{ID: 2}, Session: user.Session{ID: 20, UserID: 2}}, false, nil
	}
	return auth.Principal{}, false, user.ErrUnauthorized
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
}

// limitsRouter — маршруты как в api_routes.go: Guard → Session → PerUser.
func limitsRouter(l *RateLimits) http.Handler {
	r := chi.NewRouter()
	r.Route("/api", func(api chi.Router) {
		api.NotFound(l.NotFound(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		})).ServeHTTP)
	})
	r.Group(func(g chi.Router) {
		g.Use(l.Guard)
		g.Use(Session(limitsAuth{}, nil, Cookies{}))
		g.Use(l.PerUser)
		ok := okHandler().ServeHTTP
		g.Post("/api/auth/login", ok)
		g.Post("/api/auth/register", ok)
		g.Post("/api/guest/{token}/session", ok)
		g.Get("/api/me", ok)
		g.Patch("/api/me", ok)
		g.Post("/api/chats/{chat_id}/messages", ok)
		g.Put("/api/messages/{message_id}/reaction", ok)
		g.Delete("/api/messages/{message_id}/reaction", ok)
		g.Post("/api/invites", ok)
		g.Post("/api/chats/direct", ok)
		g.Post("/api/chats/group", ok)
	})
	return r
}

func testRequest(method, target, token string) *http.Request {
	r := httptest.NewRequestWithContext(context.Background(), method, target, nil)
	r.RemoteAddr = "10.0.1.5:4000"
	r.Header.Set("X-Forwarded-For", "203.0.113.7")
	if token != "" {
		r.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	}
	return r
}

func do(h http.Handler, method, target, token string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, testRequest(method, target, token))
	return rec
}

// expectAllowed выполняет n запросов и требует, чтобы ни один не получил 429.
func expectAllowed(t *testing.T, h http.Handler, n int, method, target, token string) {
	t.Helper()
	for i := range n {
		if rec := do(h, method, target, token); rec.Code == http.StatusTooManyRequests {
			t.Fatalf("%s %s: request %d got 429", method, target, i+1)
		}
	}
}

// expect429 проверяет ответ 429 по контракту: Retry-After и тело.
func expect429(t *testing.T, rec *httptest.ResponseRecorder, wantSecs int) {
	t.Helper()
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want 429", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got != strconv.Itoa(wantSecs) {
		t.Errorf("Retry-After %q, want %d", got, wantSecs)
	}
	var body dto.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	if body.Error.Code != dto.ErrorCodeRateLimited || body.Error.RetryAfter == nil || *body.Error.RetryAfter != wantSecs {
		t.Errorf("body %s, want rate_limited with retry_after %d", rec.Body.String(), wantSecs)
	}
	if !strings.HasPrefix(body.Error.Message, "Слишком много попыток. Попробуйте через ") {
		t.Errorf("message %q", body.Error.Message)
	}
}

func TestGuard_UnauthenticatedCeiling(t *testing.T) {
	l, c := newTestLimits(t, 1)
	h := limitsRouter(l)

	// Вошедший пользователь не считается.
	expectAllowed(t, h, 100, http.MethodGet, "/api/me", limitsToken)

	// 30 анонимных запросов (всплеск), 31-й — 429 на секунду (60/мин).
	expectAllowed(t, h, 10, http.MethodPost, "/api/auth/login", "")
	expectAllowed(t, h, 10, http.MethodGet, "/api/me", "")           // 401 без cookie
	expectAllowed(t, h, 10, http.MethodGet, "/api/unknown/path", "") // 404
	expect429(t, do(h, http.MethodPost, "/api/auth/login", ""), 1)
	expect429(t, do(h, http.MethodGet, "/api/nothing", limitsToken), 1)

	// Сессия по-прежнему работает с того же адреса.
	expectAllowed(t, h, 5, http.MethodGet, "/api/me", limitsToken)

	c.Advance(time.Second)
	expectAllowed(t, h, 1, http.MethodPost, "/api/auth/login", "")
}

func TestGuard_InvalidSessionIsChargedAfterResponse(t *testing.T) {
	l, _ := newTestLimits(t, 1)
	h := limitsRouter(l)
	for i := range 30 {
		if rec := do(h, http.MethodGet, "/api/me", "forged"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("request %d: status %d, want 401", i+1, rec.Code)
		}
	}
	// Запросы с cookie доходят до проверки сессии, но публичные уже упираются.
	expect429(t, do(h, http.MethodPost, "/api/auth/login", ""), 1)
	if rec := do(h, http.MethodGet, "/api/me", limitsToken); rec.Code != http.StatusOK {
		t.Fatalf("valid session: status %d", rec.Code)
	}
}

func TestGuard_AddressOperations(t *testing.T) {
	l, c := newTestLimits(t, 1)
	h := limitsRouter(l)

	expectAllowed(t, h, 10, http.MethodPost, "/api/guest/tok/session", "")
	expect429(t, do(h, http.MethodPost, "/api/guest/other/session", ""), 6)

	c.Advance(time.Minute)
	expectAllowed(t, h, 10, http.MethodPost, "/api/auth/register", "")
	expect429(t, do(h, http.MethodPost, "/api/auth/register", ""), 360)
}

func TestPerUser_Limits(t *testing.T) {
	l, c := newTestLimits(t, 1)
	h := limitsRouter(l)

	expectAllowed(t, h, 30, http.MethodPost, "/api/chats/1/messages", limitsToken)
	rec := do(h, http.MethodPost, "/api/chats/2/messages", limitsToken)
	expect429(t, rec, 1)
	// Другой пользователь с того же адреса не затронут.
	expectAllowed(t, h, 30, http.MethodPost, "/api/chats/1/messages", "boris-session")

	// Реакции: установка и снятие — один счётчик.
	expectAllowed(t, h, 30, http.MethodPut, "/api/messages/1/reaction", limitsToken)
	expectAllowed(t, h, 30, http.MethodDelete, "/api/messages/1/reaction", limitsToken)
	expect429(t, do(h, http.MethodPut, "/api/messages/1/reaction", limitsToken), 1)

	// Создание чатов: личные и групповые — один счётчик, 20 за 10 минут.
	expectAllowed(t, h, 10, http.MethodPost, "/api/chats/direct", "boris-session")
	expectAllowed(t, h, 10, http.MethodPost, "/api/chats/group", "boris-session")
	expect429(t, do(h, http.MethodPost, "/api/chats/direct", "boris-session"), 30)

	c.Advance(time.Hour)
	expectAllowed(t, h, 20, http.MethodPost, "/api/invites", limitsToken)
	expect429(t, do(h, http.MethodPost, "/api/invites", limitsToken), 180)
}

func TestPerUser_WriteCeiling(t *testing.T) {
	l, _ := newTestLimits(t, 1)
	h := limitsRouter(l)
	expectAllowed(t, h, 120, http.MethodPatch, "/api/me", limitsToken)
	expect429(t, do(h, http.MethodPatch, "/api/me", limitsToken), 1)
	// Чтение потолок изменяющих запросов не трогает.
	expectAllowed(t, h, 50, http.MethodGet, "/api/me", limitsToken)
	// Изменяющие запросы другого пользователя — отдельный ключ.
	expectAllowed(t, h, 10, http.MethodPatch, "/api/me", "boris-session")
}

func TestWriteRateLimited(t *testing.T) {
	for _, tt := range []struct {
		retry   time.Duration
		secs    int
		message string
	}{
		{0, 1, "Слишком много попыток. Попробуйте через 1 сек."},
		{1500 * time.Millisecond, 2, "Слишком много попыток. Попробуйте через 2 сек."},
		{time.Minute, 60, "Слишком много попыток. Попробуйте через 1 мин."},
		{61 * time.Second, 61, "Слишком много попыток. Попробуйте через 2 мин."},
	} {
		rec := httptest.NewRecorder()
		WriteRateLimited(rec, testRequest(http.MethodGet, "/api/me", ""), tt.retry)
		expect429(t, rec, tt.secs)
		var body dto.Error
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if body.Error.Message != tt.message {
			t.Errorf("retry %s: message %q, want %q", tt.retry, body.Error.Message, tt.message)
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("Cache-Control %q", rec.Header().Get("Cache-Control"))
		}
	}
}
