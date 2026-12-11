package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/usecase/ice"
)

const guestToken = "guest-token"

// fakeGuests — порт гостей: guestToken — гость guest-1, "bad-id" — гость с
// недопустимым id (двоеточие), "db-down" — сбой.
type fakeGuests struct{}

func (fakeGuests) AuthenticateGuest(_ context.Context, token string) (middleware.Guest, error) {
	switch token {
	case guestToken:
		return middleware.Guest{ID: "guest-1"}, nil
	case "bad-id":
		return middleware.Guest{ID: "a:b"}, nil
	case "db-down":
		return middleware.Guest{}, errors.New("guest store is down")
	}
	return middleware.Guest{}, user.ErrUnauthorized
}

func newICEService(t *testing.T, secret string) *ice.Service {
	t.Helper()
	cfg := ice.Config{STUNURLs: []string{"stun:turn.example.com:3478"}, TTL: 6 * time.Hour}
	if secret != "" {
		cfg.TURNURLs = []string{"turn:turn.example.com:3478?transport=udp"}
		cfg.Secret = secret
	}
	svc, err := ice.NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

type iceBody struct {
	IceServers []struct {
		Urls       []string `json:"urls"`
		Username   *string  `json:"username"`
		Credential *string  `json:"credential"`
	} `json:"ice_servers"`
	TTL int `json:"ttl"`
}

// iceOK проверяет успешный ответ ICE: 200, no-store, тело по схеме.
func iceOK(t *testing.T, rec *httptest.ResponseRecorder) iceBody {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/IceConfig", rec.Body.Bytes())
	var out iceBody
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAPI_IceServers(t *testing.T) {
	const secret = "test-secret-0123456789abcdef0123456789"
	iceSvc := newICEService(t, secret)
	target := "/api/calls/ice"

	// Порт гостей не подключён: Bearer не помогает.
	h := newAPIHandler(t, &fakeAuth{}, APIDeps{ICE: iceSvc})
	expectError(t, do(h, call{method: http.MethodGet, target: target}), http.StatusUnauthorized, "unauthorized")
	expectError(t, do(h, call{method: http.MethodGet, target: target, bearer: guestToken}), http.StatusUnauthorized, "unauthorized")
	expectError(t, do(h, call{method: http.MethodGet, target: target, token: "db-down"}), http.StatusInternalServerError, "internal")

	// Пользователь по сессии.
	rec := do(h, call{method: http.MethodGet, target: target, token: goodToken})
	cfg := iceOK(t, rec)
	if len(cfg.IceServers) != 2 || cfg.IceServers[0].Username != nil {
		t.Fatalf("user ICE config = %s", rec.Body.String())
	}
	turn := cfg.IceServers[1]
	if turn.Username == nil || turn.Credential == nil || !strings.HasSuffix(*turn.Username, ":1") || *turn.Credential == "" {
		t.Errorf("user TURN server = %s", rec.Body.String())
	}
	if cfg.TTL < 6*3600 || cfg.TTL >= 7*3600 {
		t.Errorf("ttl = %d, want [6h, 7h)", cfg.TTL)
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Error("response leaks the TURN secret")
	}

	// Гость по Bearer.
	h = newAPIHandler(t, &fakeAuth{}, APIDeps{ICE: iceSvc, Guests: fakeGuests{}})
	rec = do(h, call{method: http.MethodGet, target: target, bearer: guestToken})
	cfg = iceOK(t, rec)
	if u := cfg.IceServers[1].Username; u == nil || !strings.HasSuffix(*u, ":g-guest-1") {
		t.Errorf("guest TURN server = %s", rec.Body.String())
	}
	expectError(t, do(h, call{method: http.MethodGet, target: target, bearer: "unknown"}), http.StatusUnauthorized, "unauthorized")
	expectError(t, do(h, call{method: http.MethodGet, target: target, bearer: "db-down"}), http.StatusInternalServerError, "internal")
	// id гостя с двоеточием выдаёт сам сервер (реализация порта), а не клиент:
	// это ошибка сервера (ice.ErrInvalidPrincipal → 500 с записью в лог), а не
	// недействительный токен — 401 скрыл бы её и отправил гостя входить заново.
	expectError(t, do(h, call{method: http.MethodGet, target: target, bearer: "bad-id"}), http.StatusInternalServerError, "internal")
	// Сессия важнее Bearer: пользователь, а не гость.
	rec = do(h, call{method: http.MethodGet, target: target, token: goodToken, bearer: guestToken})
	if cfg := iceOK(t, rec); !strings.HasSuffix(*cfg.IceServers[1].Username, ":1") {
		t.Errorf("session + bearer = %s", rec.Body.String())
	}
	// Недействительная сессия, но гость есть — гость.
	rec = do(h, call{method: http.MethodGet, target: target, token: "unknown", bearer: guestToken})
	if cfg := iceOK(t, rec); !strings.HasSuffix(*cfg.IceServers[1].Username, ":g-guest-1") {
		t.Errorf("stale session + bearer = %s", rec.Body.String())
	}

	// Прочие операции Bearer не принимают.
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/me", bearer: guestToken}), http.StatusUnauthorized, "unauthorized")
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/chats", bearer: guestToken}), http.StatusUnauthorized, "unauthorized")
}

func TestAPI_IceServersWithoutTURN(t *testing.T) {
	h := newAPIHandler(t, &fakeAuth{}, APIDeps{ICE: newICEService(t, "")})
	rec := do(h, call{method: http.MethodGet, target: "/api/calls/ice", token: goodToken})
	cfg := iceOK(t, rec)
	if len(cfg.IceServers) != 1 || cfg.IceServers[0].Username != nil || cfg.TTL != 6*3600 {
		t.Errorf("STUN only = %s", rec.Body.String())
	}

	svc, err := ice.NewService(ice.Config{TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	h = newAPIHandler(t, &fakeAuth{}, APIDeps{ICE: svc})
	rec = do(h, call{method: http.MethodGet, target: "/api/calls/ice", token: goodToken})
	iceOK(t, rec)
	if !strings.Contains(rec.Body.String(), `"ice_servers":[]`) {
		t.Errorf("empty config = %s, want ice_servers []", rec.Body.String())
	}
}
