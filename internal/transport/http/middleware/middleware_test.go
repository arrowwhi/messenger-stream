package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/arrowwhi/messenger-stream/internal/pkg/weborigin"
)

// contractOperations — операции api/openapi.yaml («operationId МЕТОД путь»),
// для которых keep(security) истинно; security — nil, если у операции нет
// своего поля security.
func contractOperations(t *testing.T, keep func(security *[]map[string]any) bool) []string {
	t.Helper()
	raw, err := os.ReadFile("../../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}

	var out []string
	for path, item := range spec.Paths {
		for method, node := range item {
			var op struct {
				OperationID string            `yaml:"operationId"`
				Security    *[]map[string]any `yaml:"security"`
			}
			if method == "parameters" || node.Decode(&op) != nil || op.OperationID == "" {
				continue
			}
			if keep(op.Security) {
				out = append(out, op.OperationID+" "+strings.ToUpper(method)+" "+path)
			}
		}
	}
	sort.Strings(out)
	return out
}

func operationList(ops []Operation) []string {
	out := make([]string, 0, len(ops))
	for _, op := range ops {
		out = append(out, op.ID+" "+op.Method+" "+op.Path)
	}
	sort.Strings(out)
	return out
}

// Список публичных операций обязан совпадать с операциями `security: []`
// в контракте: новая публичная операция без правки PublicOperations (или
// наоборот) — провал теста.
func TestPublicOperationsMatchContract(t *testing.T) {
	want := contractOperations(t, func(sec *[]map[string]any) bool { return sec != nil && len(*sec) == 0 })
	got := operationList(PublicOperations)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("PublicOperations do not match security: [] in api/openapi.yaml\n got:\n  %s\nwant:\n  %s",
			strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// Список гостевых операций обязан совпадать с операциями, у которых в
// security есть guestBearer.
func TestGuestOperationsMatchContract(t *testing.T) {
	want := contractOperations(t, func(sec *[]map[string]any) bool {
		if sec == nil {
			return false
		}
		for _, req := range *sec {
			if _, ok := req["guestBearer"]; ok {
				return true
			}
		}
		return false
	})
	if len(want) == 0 {
		t.Fatal("no guestBearer operations in api/openapi.yaml")
	}
	got := operationList(GuestOperations)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("GuestOperations do not match guestBearer in api/openapi.yaml\n got:\n  %s\nwant:\n  %s",
			strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestBearerToken(t *testing.T) {
	for header, want := range map[string]string{
		"":                "",
		"Bearer":          "",
		"Bearer ":         "",
		"Basic abc":       "",
		"Bearer abc":      "abc",
		"bearer  abc ":    "abc",
		"BEARER tok.en-1": "tok.en-1",
	} {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
		if header != "" {
			r.Header.Set("Authorization", header)
		}
		got, ok := bearerToken(r)
		if got != want || ok != (want != "") {
			t.Errorf("bearerToken(%q) = %q, %v; want %q", header, got, ok, want)
		}
	}
}

func TestOriginAllowed(t *testing.T) {
	req := func(host, origin string) *http.Request {
		r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "http://"+host+"/api/x", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		return r
	}
	tests := []struct {
		public, host, origin string
		want                 bool
	}{
		{"", "localhost:8080", "http://localhost:8080", true},
		{"", "localhost:5173", "http://localhost:5173", true}, // прокси Vite не меняет Host
		{"", "localhost:8080", "http://localhost:5173", false},
		{"", "localhost:8080", "", false},
		{"", "localhost:8080", "null", false},
		{"https://stream.example.org", "app:8080", "https://stream.example.org", true},
		{"https://stream.example.org", "app:8080", "HTTPS://Stream.Example.org", true},
		{"https://stream.example.org", "stream.example.org", "http://stream.example.org", false},
		{"https://stream.example.org", "app:8080", "", false},
		// Порт по умолчанию и регистр не мешают совпадению — с обеих сторон.
		{"https://Stream.example.org:443", "app:8080", "https://stream.example.org", true},
		{"https://stream.example.org", "app:8080", "https://stream.example.org:443", true},
		{"https://stream.example.org", "app:8080", "https://stream.example.org:8443", false},
		{"", "localhost", "http://localhost:80", true},
		{"", "LOCALHOST:8080", "http://localhost:8080", true},
	}
	for _, tt := range tests {
		public, _ := weborigin.Normalize(tt.public)
		if got := originAllowed(req(tt.host, tt.origin), public); got != tt.want {
			t.Errorf("public %q, host %q, origin %q: %v, want %v", tt.public, tt.host, tt.origin, got, tt.want)
		}
	}
}

func TestCookies(t *testing.T) {
	set := Cookies{Secure: true}.Session("tok")
	if set != "stream_session=tok; Path=/; Max-Age=2592000; HttpOnly; Secure; SameSite=Lax" {
		t.Errorf("Session cookie = %q", set)
	}
	clear := Cookies{}.Clear()
	if clear != "stream_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax" {
		t.Errorf("Clear cookie = %q", clear)
	}
}

func TestContextHelpers(t *testing.T) {
	if _, ok := UserFrom(context.Background()); ok {
		t.Error("empty context has no user")
	}
	if _, ok := SessionFrom(context.Background()); ok {
		t.Error("empty context has no session")
	}
	if _, ok := GuestFrom(context.Background()); ok {
		t.Error("empty context has no guest")
	}
	if g, ok := GuestFrom(WithGuest(context.Background(), Guest{ID: "x"})); !ok || g.ID != "x" {
		t.Errorf("GuestFrom = %+v, %v", g, ok)
	}
}
