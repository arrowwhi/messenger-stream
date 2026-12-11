package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
)

// TestNewServerTrustedProxyHops проверяет, что NewServer передаёт число
// прокси в RealIP библиотеки: RemoteAddr (и адрес в access-логе) берётся из
// X-Forwarded-For справа, а подделанные True-Client-IP и X-Real-IP
// не учитываются.
func TestNewServerTrustedProxyHops(t *testing.T) {
	const conn = "10.0.0.5:41234" // адрес Traefik

	tests := []struct {
		name string
		hops int
		want string
	}{
		{name: "no proxy keeps the connection address", hops: 0, want: conn},
		{name: "one proxy takes the rightmost element", hops: 1, want: "203.0.113.7"},
		{name: "two proxies take the second element from the right", hops: 2, want: "198.51.100.3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, err := NewServer(config.HTTP{Host: "127.0.0.1", Port: "0"}, DefaultTimeouts(time.Second), tt.hops, health.New())
			if err != nil {
				t.Fatalf("NewServer: %v", err)
			}

			var got string
			srv.Router().Get("/ip", func(w http.ResponseWriter, r *http.Request) {
				got = r.RemoteAddr
				w.WriteHeader(http.StatusNoContent)
			})

			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/ip", nil)
			req.RemoteAddr = conn
			req.Header.Set("True-Client-IP", "192.0.2.1")
			req.Header.Set("X-Real-IP", "192.0.2.2")
			req.Header.Set("X-Forwarded-For", "198.51.100.3, 203.0.113.7")
			srv.Handler().ServeHTTP(httptest.NewRecorder(), req)

			if got != tt.want {
				t.Errorf("RemoteAddr = %q, want %q", got, tt.want)
			}
		})
	}
}
