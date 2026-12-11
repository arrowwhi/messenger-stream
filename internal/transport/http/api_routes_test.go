package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"
	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth/mocks"
)

const (
	testOrigin = "http://example.com" // httptest.NewRequest ставит Host example.com
	goodToken  = "good-token"
	staleToken = "stale-token"
)

var (
	apiNow = time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	annaU  = user.User{ID: 1, Login: "anna", Name: "Анна Смирнова", Email: "anna@example.org"}
	mashaU = user.User{ID: 3, Login: "masha", Name: "Маша Петрова"}
)

// fakeAuth — usecase на функциях: каждый тест задаёт только нужное.
type fakeAuth struct {
	register      func(auth.RegisterInput) (auth.Authenticated, error)
	login         func(login, password string) (auth.Authenticated, error)
	logoutID      int64
	updateMe      func(auth.ProfileInput) (user.User, error)
	createInvite  func() (user.Invite, error)
	listInvites   func(limit int, cursor string) (auth.InvitePage, error)
	revokeInvite  func(id int64) error
	invitePreview func(code string) (string, error)
	searchUsers   func(q string, limit int, cursor string) (auth.UserPage, error)
	usersByIDs    func(ids []int64) ([]user.User, error)
}

func (f *fakeAuth) Authenticate(_ context.Context, token string) (auth.Principal, bool, error) {
	sess := user.Session{ID: 42, UserID: 1, LastSeenAt: apiNow, ExpiresAt: apiNow.Add(user.SessionTTL)}
	switch token {
	case goodToken:
		return auth.Principal{User: annaU, Session: sess}, false, nil
	case staleToken:
		return auth.Principal{User: annaU, Session: sess}, true, nil
	case "db-down":
		return auth.Principal{}, false, errors.New("db is down")
	}
	return auth.Principal{}, false, user.ErrUnauthorized
}

func (f *fakeAuth) Register(_ context.Context, in auth.RegisterInput) (auth.Authenticated, error) {
	return f.register(in)
}

func (f *fakeAuth) Login(_ context.Context, login, password string) (auth.Authenticated, error) {
	return f.login(login, password)
}

func (f *fakeAuth) Logout(_ context.Context, sessionID int64) error {
	f.logoutID = sessionID
	return nil
}

func (f *fakeAuth) Me(_ context.Context, id int64) (user.User, error) {
	if id != annaU.ID {
		return user.User{}, user.ErrNotFound
	}
	return annaU, nil
}

func (f *fakeAuth) UpdateMe(_ context.Context, _ int64, in auth.ProfileInput) (user.User, error) {
	return f.updateMe(in)
}

func (f *fakeAuth) CreateInvite(context.Context, int64) (user.Invite, error) { return f.createInvite() }

func (f *fakeAuth) ListInvites(_ context.Context, _ int64, limit int, cursor string) (auth.InvitePage, error) {
	return f.listInvites(limit, cursor)
}

func (f *fakeAuth) RevokeInvite(_ context.Context, _, id int64) error { return f.revokeInvite(id) }

func (f *fakeAuth) InvitePreview(_ context.Context, code string) (string, error) {
	return f.invitePreview(code)
}

func (f *fakeAuth) SearchUsers(_ context.Context, _ int64, q string, limit int, cursor string) (auth.UserPage, error) {
	return f.searchUsers(q, limit, cursor)
}

func (f *fakeAuth) UsersByIDs(_ context.Context, ids []int64) ([]user.User, error) {
	return f.usersByIDs(ids)
}

func newAPIHandler(t *testing.T, f *fakeAuth, deps APIDeps) http.Handler {
	t.Helper()
	srv, err := NewServer(config.HTTP{Host: "127.0.0.1", Port: "0"}, DefaultTimeouts(time.Second), 0, health.New())
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	deps.Auth = f
	RegisterRoutes(srv.Router(), RouterDeps{
		SPA: handler.NewSPA(fstest.MapFS{"index.html": {Data: []byte(testIndex)}}),
		API: &deps,
	})
	return srv.Handler()
}

type call struct {
	method, target, body string
	token                string // cookie stream_session; пусто — без cookie
	bearer               string // Authorization: Bearer; пусто — без заголовка
	origin               string // заголовок Origin; "-" — без заголовка
}

func do(h http.Handler, c call) *httptest.ResponseRecorder {
	var body io.Reader
	if c.body != "" {
		body = strings.NewReader(c.body)
	}
	req := httptest.NewRequestWithContext(context.Background(), c.method, c.target, body)
	if c.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.AddCookie(&http.Cookie{Name: "stream_session", Value: c.token})
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	switch c.origin {
	case "":
		req.Header.Set("Origin", testOrigin)
	case "-":
	default:
		req.Header.Set("Origin", c.origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// expectError проверяет статус, код ошибки и формат тела по схеме Error.
func expectError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d; body %s", rec.Code, status, rec.Body.String())
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/Error", rec.Body.Bytes())
	var body struct {
		Error map[string]any `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %s", rec.Body.String())
	}
	if body.Error["code"] != code {
		t.Fatalf("error code %v, want %s; body %s", body.Error["code"], code, rec.Body.String())
	}
	return body.Error
}

func TestAPI_LoginSetsSessionCookie(t *testing.T) {
	f := &fakeAuth{login: func(login, password string) (auth.Authenticated, error) {
		if login != "anna" || password != "correct-horse" {
			return auth.Authenticated{}, user.ErrInvalidCredentials
		}
		return auth.Authenticated{User: annaU, Token: "new-token"}, nil
	}}

	for _, secure := range []bool{false, true} {
		h := newAPIHandler(t, f, APIDeps{SecureCookies: secure})
		rec := do(h, call{method: http.MethodPost, target: "/api/auth/login", body: `{"login":"anna","password":"correct-horse"}`})
		if rec.Code != http.StatusOK {
			t.Fatalf("login: %d %s", rec.Code, rec.Body.String())
		}
		schematest.ValidateJSON(t, "schemas/Me.yaml", rec.Body.Bytes())

		ck := rec.Header().Get("Set-Cookie")
		for _, attr := range []string{"stream_session=new-token", "Path=/", "HttpOnly", "SameSite=Lax", "Max-Age=2592000"} {
			if !strings.Contains(ck, attr) {
				t.Errorf("Set-Cookie %q lacks %q", ck, attr)
			}
		}
		if strings.Contains(ck, "Secure") != secure {
			t.Errorf("Set-Cookie %q: Secure must be %v", ck, secure)
		}
	}

	h := newAPIHandler(t, f, APIDeps{})
	rec := do(h, call{method: http.MethodPost, target: "/api/auth/login", body: `{"login":"anna","password":"nope-nope"}`})
	expectError(t, rec, http.StatusUnauthorized, "invalid_credentials")
	if rec.Header().Get("Set-Cookie") != "" {
		t.Error("failed login must not set a cookie")
	}
}

func TestAPI_Register(t *testing.T) {
	var got auth.RegisterInput
	f := &fakeAuth{register: func(in auth.RegisterInput) (auth.Authenticated, error) {
		got = in
		switch in.Login {
		case "taken":
			return auth.Authenticated{}, user.ErrLoginTaken
		case "bad":
			return auth.Authenticated{}, user.Fields(map[string]error{"login": field.ErrTooShort, "password": field.ErrTooLong})
		case "dead":
			return auth.Authenticated{}, user.ErrInviteInvalid
		}
		return auth.Authenticated{User: mashaU, Token: "t"}, nil
	}}
	h := newAPIHandler(t, f, APIDeps{})
	body := func(login string) string {
		return `{"invite_code":"aW52aXRlQ29kZTAwMDAx","name":"Маша","login":"` + login + `","password":"correct-horse","email":"m@example.org"}`
	}

	rec := do(h, call{method: http.MethodPost, target: "/api/auth/register", body: body("masha")})
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Header().Get("Set-Cookie"), "stream_session=t") {
		t.Fatalf("register: %d %s %q", rec.Code, rec.Body.String(), rec.Header().Get("Set-Cookie"))
	}
	schematest.ValidateJSON(t, "schemas/Me.yaml", rec.Body.Bytes())
	if got.Email != "m@example.org" || got.InviteCode != "aW52aXRlQ29kZTAwMDAx" {
		t.Errorf("register input = %+v", got)
	}

	errObj := expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/register", body: body("taken")}),
		http.StatusConflict, "login_taken")
	if fields, _ := errObj["fields"].(map[string]any); fields["login"] != "taken" {
		t.Errorf("login_taken fields = %v", errObj["fields"])
	}

	errObj = expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/register", body: body("bad")}),
		http.StatusUnprocessableEntity, "validation_failed")
	if fields, _ := errObj["fields"].(map[string]any); fields["login"] != "too_short" || fields["password"] != "too_long" {
		t.Errorf("validation fields = %v", errObj["fields"])
	}

	expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/register", body: body("dead")}),
		http.StatusNotFound, "invite_invalid")
	expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/register", body: `{"login":`}),
		http.StatusBadRequest, "bad_request")

	// Email проверяется уже при разборе тела (openapi_types.Email), но это
	// ошибка поля: 422 с fields.email, как у PATCH /api/me. Пустая строка —
	// тоже ошибка: «нет email» в контракте — null.
	for _, email := range []string{`"bad"`, `""`, `"user@example.org."`, `"a..b@example.org"`} {
		in := `{"invite_code":"aW52aXRlQ29kZTAwMDAx","name":"Маша","login":"masha","password":"correct-horse","email":` + email + `}`
		errObj = expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/register", body: in}),
			http.StatusUnprocessableEntity, "validation_failed")
		if fields, _ := errObj["fields"].(map[string]any); fields["email"] != "invalid_format" || len(fields) != 1 {
			t.Errorf("email %s: fields = %v", email, errObj["fields"])
		}
	}
	got = auth.RegisterInput{}
	nullEmail := `{"invite_code":"aW52aXRlQ29kZTAwMDAx","name":"Маша","login":"masha","password":"correct-horse","email":null}`
	if rec := do(h, call{method: http.MethodPost, target: "/api/auth/register", body: nullEmail}); rec.Code != http.StatusCreated || got.Email != "" {
		t.Errorf("register with null email: %d %s, input %+v", rec.Code, rec.Body.String(), got)
	}
	expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/register"}),
		http.StatusBadRequest, "bad_request")
}

func TestAPI_OriginCheck(t *testing.T) {
	f := &fakeAuth{login: func(string, string) (auth.Authenticated, error) {
		return auth.Authenticated{User: annaU, Token: "x"}, nil
	}}
	login := `{"login":"anna","password":"correct-horse"}`

	h := newAPIHandler(t, f, APIDeps{})
	expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/login", body: login, origin: "-"}),
		http.StatusForbidden, "origin_invalid")
	expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/login", body: login, origin: "http://evil.test"}),
		http.StatusForbidden, "origin_invalid")
	expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/login", body: login, origin: "null"}),
		http.StatusForbidden, "origin_invalid")
	// dev без PUBLIC_URL: Origin совпадает с Host — пропускаем.
	if rec := do(h, call{method: http.MethodPost, target: "/api/auth/login", body: login}); rec.Code != http.StatusOK {
		t.Errorf("same-origin login: %d %s", rec.Code, rec.Body.String())
	}
	// Безопасные методы Origin не требуют.
	if rec := do(h, call{method: http.MethodGet, target: "/api/me", token: goodToken, origin: "-"}); rec.Code != http.StatusOK {
		t.Errorf("GET without Origin: %d", rec.Code)
	}
	// Изменяющий запрос с сессией, но без Origin — тоже 403.
	expectError(t, do(h, call{method: http.MethodPost, target: "/api/invites", token: goodToken, origin: "-"}),
		http.StatusForbidden, "origin_invalid")

	// С PUBLIC_URL эталон — он, а не Host.
	h = newAPIHandler(t, f, APIDeps{PublicOrigin: "https://stream.example.org"})
	expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/login", body: login}),
		http.StatusForbidden, "origin_invalid")
	if rec := do(h, call{method: http.MethodPost, target: "/api/auth/login", body: login, origin: "https://stream.example.org"}); rec.Code != http.StatusOK {
		t.Errorf("login with PUBLIC_URL origin: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAPI_SessionRequired(t *testing.T) {
	f := &fakeAuth{updateMe: func(auth.ProfileInput) (user.User, error) { return annaU, nil }}
	h := newAPIHandler(t, f, APIDeps{})

	expectError(t, do(h, call{method: http.MethodGet, target: "/api/me"}), http.StatusUnauthorized, "unauthorized")
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/me", token: "unknown"}), http.StatusUnauthorized, "unauthorized")
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/me", token: "db-down"}), http.StatusInternalServerError, "internal")

	// 401 раньше 400: кривое тело и кривые параметры без сессии.
	expectError(t, do(h, call{method: http.MethodPatch, target: "/api/me", body: `{not json`}), http.StatusUnauthorized, "unauthorized")
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/users?limit=abc"}), http.StatusUnauthorized, "unauthorized")
	expectError(t, do(h, call{method: http.MethodDelete, target: "/api/invites/abc"}), http.StatusUnauthorized, "unauthorized")
	// С сессией те же запросы — 400.
	expectError(t, do(h, call{method: http.MethodPatch, target: "/api/me", body: `{not json`, token: goodToken}), http.StatusBadRequest, "bad_request")
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/users?limit=abc", token: goodToken}), http.StatusBadRequest, "bad_request")
	expectError(t, do(h, call{method: http.MethodPatch, target: "/api/me", body: `{}`, token: goodToken}), http.StatusBadRequest, "bad_request")

	// ICE без сессии и без гостя — 401 (подробно — TestAPI_IceServers).
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/calls/ice"}), http.StatusUnauthorized, "unauthorized")

	rec := do(h, call{method: http.MethodGet, target: "/api/me", token: goodToken})
	if rec.Code != http.StatusOK || rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("GET /api/me: %d, Set-Cookie %q", rec.Code, rec.Header().Get("Set-Cookie"))
	}
	schematest.ValidateJSON(t, "schemas/Me.yaml", rec.Body.Bytes())

	rec = do(h, call{method: http.MethodPatch, target: "/api/me", body: `{"name":"Аня"}`, token: goodToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/me: %d %s", rec.Code, rec.Body.String())
	}
}

func TestAPI_RenewedSessionResetsCookie(t *testing.T) {
	h := newAPIHandler(t, &fakeAuth{}, APIDeps{SecureCookies: true})
	rec := do(h, call{method: http.MethodGet, target: "/api/me", token: staleToken})
	ck := rec.Header().Get("Set-Cookie")
	if rec.Code != http.StatusOK || !strings.Contains(ck, "stream_session="+staleToken) ||
		!strings.Contains(ck, "Max-Age=2592000") || !strings.Contains(ck, "Secure") {
		t.Errorf("renewed session: %d, Set-Cookie %q", rec.Code, ck)
	}
}

func TestAPI_Logout(t *testing.T) {
	f := &fakeAuth{}
	h := newAPIHandler(t, f, APIDeps{})
	expectError(t, do(h, call{method: http.MethodPost, target: "/api/auth/logout"}), http.StatusUnauthorized, "unauthorized")

	// Даже если сессию одновременно продлили, cookie в ответе — стирающая.
	rec := do(h, call{method: http.MethodPost, target: "/api/auth/logout", token: staleToken})
	ck := rec.Header().Values("Set-Cookie")
	if rec.Code != http.StatusNoContent || len(ck) != 1 || !strings.Contains(ck[0], "stream_session=;") ||
		!strings.Contains(ck[0], "Max-Age=0") || !strings.Contains(ck[0], "HttpOnly") || !strings.Contains(ck[0], "SameSite=Lax") {
		t.Errorf("logout: %d, Set-Cookie %q", rec.Code, ck)
	}
	if f.logoutID != 42 {
		t.Errorf("logout closed session %d, want current 42", f.logoutID)
	}
}

// sessionCloser запоминает, соединения каких сессий закрыли.
type sessionCloser struct{ closed []int64 }

func (s *sessionCloser) CloseSession(id int64) { s.closed = append(s.closed, id) }

func TestAPI_LogoutClosesWebSockets(t *testing.T) {
	ws := &sessionCloser{}
	h := newAPIHandler(t, &fakeAuth{}, APIDeps{WSSessions: ws})

	if rec := do(h, call{method: http.MethodPost, target: "/api/auth/logout", token: staleToken}); rec.Code != http.StatusNoContent {
		t.Fatalf("logout: %d", rec.Code)
	}
	if len(ws.closed) != 1 || ws.closed[0] != 42 {
		t.Errorf("closed WebSocket sessions %v, want [42]", ws.closed)
	}
}

func TestAPI_Invites(t *testing.T) {
	used := apiNow
	f := &fakeAuth{
		createInvite: func() (user.Invite, error) {
			return user.Invite{ID: 8, Code: "bmV3SW52aXRlQ29kZTAy", CreatedBy: 1, CreatedAt: apiNow}, nil
		},
		listInvites: func(limit int, cursor string) (auth.InvitePage, error) {
			if cursor == "bad" {
				return auth.InvitePage{}, auth.ErrInvalidCursor
			}
			return auth.InvitePage{Items: []user.InviteWithUser{
				{Invite: user.Invite{ID: 8, Code: "bmV3SW52aXRlQ29kZTAy", CreatedAt: apiNow}},
				{Invite: user.Invite{ID: 7, Code: "aW52aXRlQ29kZTAwMDAx", CreatedAt: apiNow, UsedBy: 3, UsedAt: &used}, UsedBy: &mashaU},
			}, NextCursor: "next"}, nil
		},
		revokeInvite: func(id int64) error {
			switch id {
			case 7:
				return user.ErrInviteUsed
			case 9:
				return user.ErrNotFound
			}
			return nil
		},
		invitePreview: func(code string) (string, error) {
			if code != "aW52aXRlQ29kZTAwMDAx" {
				return "", user.ErrInviteInvalid
			}
			return annaU.Name, nil
		},
	}
	h := newAPIHandler(t, f, APIDeps{})

	rec := do(h, call{method: http.MethodPost, target: "/api/invites", token: goodToken})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create invite: %d %s", rec.Code, rec.Body.String())
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/Invite", rec.Body.Bytes())

	f.createInvite = func() (user.Invite, error) { return user.Invite{}, user.ErrInviteLimit }
	expectError(t, do(h, call{method: http.MethodPost, target: "/api/invites", token: goodToken}), http.StatusConflict, "invite_limit")

	rec = do(h, call{method: http.MethodGet, target: "/api/invites?limit=2", token: goodToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("list invites: %d %s", rec.Code, rec.Body.String())
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/InviteList", rec.Body.Bytes())
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/invites?cursor=bad", token: goodToken}), http.StatusBadRequest, "bad_request")
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/invites?limit=0", token: goodToken}), http.StatusBadRequest, "bad_request")
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/invites?limit=101", token: goodToken}), http.StatusBadRequest, "bad_request")

	if rec := do(h, call{method: http.MethodDelete, target: "/api/invites/8", token: goodToken}); rec.Code != http.StatusNoContent {
		t.Errorf("revoke: %d %s", rec.Code, rec.Body.String())
	}
	expectError(t, do(h, call{method: http.MethodDelete, target: "/api/invites/7", token: goodToken}), http.StatusConflict, "invite_used")
	expectError(t, do(h, call{method: http.MethodDelete, target: "/api/invites/9", token: goodToken}), http.StatusNotFound, "not_found")

	// Превью — публичное: без cookie.
	rec = do(h, call{method: http.MethodGet, target: "/api/invites/by-code/aW52aXRlQ29kZTAwMDAx"})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), annaU.Name) {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/InvitePreview", rec.Body.Bytes())
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/invites/by-code/dead-invite-code-000"}), http.StatusNotFound, "invite_invalid")
}

func TestAPI_SearchUsers(t *testing.T) {
	var gotQ string
	var gotIDs []int64
	f := &fakeAuth{
		searchUsers: func(q string, _ int, _ string) (auth.UserPage, error) {
			gotQ = q
			return auth.UserPage{Items: []user.User{mashaU}, NextCursor: "c"}, nil
		},
		usersByIDs: func(ids []int64) ([]user.User, error) {
			gotIDs = ids
			return []user.User{annaU}, nil
		},
	}
	h := newAPIHandler(t, f, APIDeps{})

	rec := do(h, call{method: http.MethodGet, target: "/api/users?q=%D0%BC%D0%B0", token: goodToken})
	if rec.Code != http.StatusOK || gotQ != "ма" {
		t.Fatalf("search: %d %s, q=%q", rec.Code, rec.Body.String(), gotQ)
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/UserList", rec.Body.Bytes())

	rec = do(h, call{method: http.MethodGet, target: "/api/users?ids=1,3", token: goodToken})
	if rec.Code != http.StatusOK || len(gotIDs) != 2 || gotIDs[1] != 3 {
		t.Fatalf("by ids: %d %s, ids=%v", rec.Code, rec.Body.String(), gotIDs)
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/UserList", rec.Body.Bytes())
	if !strings.Contains(rec.Body.String(), `"next_cursor":null`) {
		t.Errorf("ids response must have next_cursor null: %s", rec.Body.String())
	}

	for _, target := range []string{
		"/api/users?ids=1&q=a", "/api/users?ids=1&cursor=x", "/api/users?ids=0", "/api/users?ids=a",
		"/api/users?q=" + strings.Repeat("a", 65), "/api/users?limit=0",
	} {
		expectError(t, do(h, call{method: http.MethodGet, target: target, token: goodToken}), http.StatusBadRequest, "bad_request")
	}
	many := make([]string, 101)
	for i := range many {
		many[i] = "1"
	}
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/users?ids=" + strings.Join(many, ","), token: goodToken}),
		http.StatusBadRequest, "bad_request")

	f.searchUsers = func(string, int, string) (auth.UserPage, error) { return auth.UserPage{}, errors.New("boom") }
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/users", token: goodToken}), http.StatusInternalServerError, "internal")
}

func TestAPI_UnimplementedAndUnknown(t *testing.T) {
	h := newAPIHandler(t, &fakeAuth{}, APIDeps{})

	expectError(t, do(h, call{method: http.MethodGet, target: "/api/chats", token: goodToken}), http.StatusNotImplemented, "internal")
	// Сервис ICE не передан (APIDeps.ICE nil) — 501, а не паника.
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/calls/ice", token: goodToken}), http.StatusNotImplemented, "internal")
	// Публичные гостевые операции не требуют сессии и пока не реализованы.
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/guest/aW52aXRlQ29kZTAwMDAx"}), http.StatusNotImplemented, "internal")

	for _, c := range []call{
		{method: http.MethodGet, target: "/api/unknown"},
		{method: http.MethodGet, target: "/api/v1/deep/path", token: goodToken},
		{method: http.MethodPost, target: "/api/me", token: goodToken}, // метода нет у пути
		{method: http.MethodGet, target: "/api"},
	} {
		rec := do(h, c)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) {
			t.Errorf("%s %s: %d %s", c.method, c.target, rec.Code, rec.Body.String())
		}
	}

	// SPA по-прежнему отдаёт фронтенд.
	if rec := do(h, call{method: http.MethodGet, target: "/register/abc"}); rec.Code != http.StatusOK || rec.Body.String() != testIndex {
		t.Errorf("SPA: %d %q", rec.Code, rec.Body.String())
	}
}

// Email, который проходил простые правила, но не сериализуется (net/mail),
// раньше сохранялся и ронял /api/me и вход в 500. Теперь сценарий профиля
// (настоящий auth.Service; репозиторий до него не доходит) отвечает 422, и
// профиль остаётся доступен.
func TestAPI_UpdateMeRejectsUnserializableEmail(t *testing.T) {
	ctrl := gomock.NewController(t)
	hasher := mocks.NewMockPasswordHasher(ctrl)
	hasher.EXPECT().Hash(gomock.Any()).Return("$dummy", nil)
	svc, err := auth.NewService(auth.Deps{
		Users:    mocks.NewMockUserRepository(ctrl), // вызовов не ожидается
		Sessions: mocks.NewMockSessionRepository(ctrl),
		Invites:  mocks.NewMockInviteRepository(ctrl),
		Tx:       mocks.NewMockTransactor(ctrl),
		Hasher:   hasher,
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeAuth{updateMe: func(in auth.ProfileInput) (user.User, error) {
		return svc.UpdateMe(context.Background(), annaU.ID, in)
	}}
	h := newAPIHandler(t, f, APIDeps{})

	for _, email := range []string{"user@example.org.", "a..b@example.org", "a,b@example.org"} {
		errObj := expectError(t, do(h, call{
			method: http.MethodPatch, target: "/api/me", token: goodToken,
			body: `{"email":"` + email + `"}`,
		}), http.StatusUnprocessableEntity, "validation_failed")
		if fields, _ := errObj["fields"].(map[string]any); fields["email"] != "invalid_format" {
			t.Errorf("PATCH email %q: fields = %v", email, errObj["fields"])
		}
	}

	rec := do(h, call{method: http.MethodGet, target: "/api/me", token: goodToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/me after rejected PATCH: %d %s", rec.Code, rec.Body.String())
	}
	schematest.ValidateJSON(t, "schemas/Me.yaml", rec.Body.Bytes())
}
