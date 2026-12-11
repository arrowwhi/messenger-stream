package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

const testIndex = `<!doctype html><html lang="ru"><body><div id="root"></div></body></html>`

func builtDist() fstest.MapFS {
	return fstest.MapFS{
		"index.html":           {Data: []byte(testIndex)},
		"assets/index-abc1.js": {Data: []byte("console.log('stream')")},
		"favicon.svg":          {Data: []byte("<svg/>")},
		".gitkeep":             {Data: nil},
	}
}

func serve(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, target, nil))
	return rec
}

func TestSPA_ServesIndex(t *testing.T) {
	spa := NewSPA(builtDist())
	if !spa.Built() {
		t.Fatal("Built() = false for dist with index.html")
	}

	for _, target := range []string{"/", "/index.html"} {
		rec := serve(spa, http.MethodGet, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d", target, rec.Code)
		}
		if rec.Body.String() != testIndex {
			t.Errorf("GET %s: body %q, want index.html", target, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != cacheNoCache {
			t.Errorf("GET %s: Cache-Control %q, want %q", target, got, cacheNoCache)
		}
		if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
			t.Errorf("GET %s: Content-Type %q", target, got)
		}
	}
}

func TestSPA_ServesAssetsImmutable(t *testing.T) {
	rec := serve(NewSPA(builtDist()), http.MethodGet, "/assets/index-abc1.js")

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if rec.Body.String() != "console.log('stream')" {
		t.Errorf("body %q", rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != cacheImmutable {
		t.Errorf("Cache-Control %q, want %q", got, cacheImmutable)
	}
}

func TestSPA_RootFilesAreRevalidated(t *testing.T) {
	rec := serve(NewSPA(builtDist()), http.MethodGet, "/favicon.svg")

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != cacheNoCache {
		t.Errorf("Cache-Control %q, want %q", got, cacheNoCache)
	}
}

func TestSPA_FallsBackToIndex(t *testing.T) {
	spa := NewSPA(builtDist())

	for _, target := range []string{"/chats/42", "/g/some-token", "/settings/", "/assets"} {
		rec := serve(spa, http.MethodGet, target)
		if rec.Code != http.StatusOK || rec.Body.String() != testIndex {
			t.Errorf("GET %s: status %d, body %q; want index.html", target, rec.Code, rec.Body.String())
		}
	}
}

func TestSPA_MissingAssetIs404(t *testing.T) {
	rec := serve(NewSPA(builtDist()), http.MethodGet, "/assets/old-build.js")

	if rec.Code != http.StatusNotFound {
		t.Errorf("status %d, want 404", rec.Code)
	}
}

func TestSPA_ScannerPathsAre404(t *testing.T) {
	spa := NewSPA(builtDist())

	for _, target := range []string{
		"/.env", "/dump.sql", "/wp-login.php", "/.git/config", "/wp-admin", "/wp-admin/setup",
		"/backup/db.tar.gz", "/chats/1.php", "/favicon.ico",
	} {
		rec := serve(spa, http.MethodGet, target)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "<html") {
			t.Errorf("GET %s: status %d, body %q; want plain 404", target, rec.Code, rec.Body.String())
		}
	}

	// Маршруты фронтенда точек не содержат — по-прежнему index.html.
	for _, target := range []string{
		"/chats", "/chats/123", "/chats/123/info", "/settings", "/login",
		"/register/Ab3_x-Yz09Kq7LmN2pQr4s", "/g/tok_EN-1234567890abcdef", "/unknown/page",
	} {
		rec := serve(spa, http.MethodGet, target)
		if rec.Code != http.StatusOK || rec.Body.String() != testIndex {
			t.Errorf("GET %s: status %d; want index.html", target, rec.Code)
		}
	}

	// Существующий файл с точкой отдаётся как есть.
	if rec := serve(spa, http.MethodGet, "/favicon.svg"); rec.Code != http.StatusOK {
		t.Errorf("GET /favicon.svg: status %d", rec.Code)
	}
}

func TestSPA_DoesNotInterceptServicePaths(t *testing.T) {
	spa := NewSPA(builtDist())

	for _, target := range []string{"/api", "/api/", "/api/v1/chats", "/api/../api/x"} {
		rec := serve(spa, http.MethodGet, target)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want 404", target, rec.Code)
			continue
		}
		var body errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Errorf("GET %s: body is not JSON: %q", target, rec.Body.String())
			continue
		}
		if body.Error.Code != CodeNotFound {
			t.Errorf("GET %s: error code %q, want %q", target, body.Error.Code, CodeNotFound)
		}
	}

	for _, target := range []string{"/ws", "/healthz", "/ready", "/ready/x"} {
		rec := serve(spa, http.MethodGet, target)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "<html") {
			t.Errorf("GET %s: status %d, body %q; want plain 404", target, rec.Code, rec.Body.String())
		}
	}
}

func TestSPA_HeadAndMethods(t *testing.T) {
	spa := NewSPA(builtDist())

	if rec := serve(spa, http.MethodHead, "/chats"); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD: status %d, body len %d", rec.Code, rec.Body.Len())
	}

	rec := serve(spa, http.MethodPost, "/chats")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: status %d, want 405", rec.Code)
	}
	if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("POST: Allow %q", got)
	}
}

func TestSPA_NotBuilt(t *testing.T) {
	spa := NewSPA(fstest.MapFS{".gitkeep": {Data: nil}})
	if spa.Built() {
		t.Fatal("Built() = true for empty dist")
	}

	rec := serve(spa, http.MethodGet, "/")
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Фронтенд не собран") {
		t.Errorf("body %q does not explain that the frontend is not built", rec.Body.String())
	}

	// API при этом отвечает как обычно.
	if rec := serve(spa, http.MethodGet, "/api/x"); rec.Code != http.StatusNotFound {
		t.Errorf("GET /api/x: status %d, want 404", rec.Code)
	}
}
