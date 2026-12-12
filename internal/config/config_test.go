package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// configKeys — все переменные, которые читает Load. Тест очищает их, чтобы
// окружение разработчика не влияло на результат.
var configKeys = []string{
	"APP_ENV", "LOG_LEVEL", "SHUTDOWN_TIMEOUT",
	"HTTP_HOST", "HTTP_PORT", "PUBLIC_URL",
	"POSTGRES_DSN", "POSTGRES_MAX_CONNS", "POSTGRES_MIN_CONNS", "POSTGRES_SLOW_QUERY_THRESHOLD",
	"STUN_URLS", "TURN_URLS", "TURN_SECRET", "TURN_TTL",
	"RATE_LIMIT_ENABLED", "TRUSTED_PROXY_HOPS", "RATE_LIMIT_MAX_KEYS",
}

func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range configKeys {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
}

func TestLoad_Defaults(t *testing.T) {
	clearEnv(t)
	t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.App.Env != EnvDev || cfg.App.IsProd() {
		t.Errorf("App.Env = %q, want %q", cfg.App.Env, EnvDev)
	}
	if cfg.App.LogLevel != "info" {
		t.Errorf("App.LogLevel = %q, want info", cfg.App.LogLevel)
	}
	if cfg.App.ShutdownTimeout != 15*time.Second {
		t.Errorf("App.ShutdownTimeout = %s, want 15s", cfg.App.ShutdownTimeout)
	}
	if cfg.HTTP.Host != DefaultHTTPHost || cfg.HTTP.Port != DefaultHTTPPort {
		t.Errorf("HTTP = %s:%s, want %s:%s", cfg.HTTP.Host, cfg.HTTP.Port, DefaultHTTPHost, DefaultHTTPPort)
	}
	if cfg.HTTP.PublicURL != "" {
		t.Errorf("HTTP.PublicURL = %q, want empty", cfg.HTTP.PublicURL)
	}
	if cfg.Postgres.MaxConns != 5 || cfg.Postgres.MinConns != 1 {
		t.Errorf("Postgres conns = %d/%d, want 1/5", cfg.Postgres.MinConns, cfg.Postgres.MaxConns)
	}
	if cfg.ICE.STUNURLs != nil || cfg.ICE.TURNURLs != nil || cfg.ICE.TURNSecret != "" ||
		cfg.ICE.TURNEnabled() || cfg.ICE.TURNTTL != 6*time.Hour {
		t.Errorf("ICE = %+v, want empty with 6h TTL", cfg.ICE)
	}
	if want := (RateLimit{Enabled: true, TrustedProxyHops: 1, MaxKeys: 10000}); cfg.RateLimit != want {
		t.Errorf("RateLimit = %+v, want %+v", cfg.RateLimit, want)
	}
}

func TestLoad_Overrides(t *testing.T) {
	clearEnv(t)
	t.Setenv("POSTGRES_DSN", "postgres://u:p@db:5432/stream")
	t.Setenv("APP_ENV", "prod")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("HTTP_HOST", "127.0.0.1")
	t.Setenv("HTTP_PORT", "9000")
	t.Setenv("PUBLIC_URL", "https://stream.example.com/")
	t.Setenv("POSTGRES_MAX_CONNS", "10")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if !cfg.App.IsProd() {
		t.Errorf("App.IsProd() = false, want true")
	}
	if cfg.HTTP.Port != "9000" || cfg.HTTP.Host != "127.0.0.1" {
		t.Errorf("HTTP = %s:%s", cfg.HTTP.Host, cfg.HTTP.Port)
	}
	if cfg.HTTP.PublicURL != "https://stream.example.com" {
		t.Errorf("PublicURL = %q, want trailing slash trimmed", cfg.HTTP.PublicURL)
	}
	if cfg.Postgres.MaxConns != 10 {
		t.Errorf("MaxConns = %d, want 10", cfg.Postgres.MaxConns)
	}
}

func TestLoad_RequiresDSN(t *testing.T) {
	clearEnv(t)

	_, err := Load("")
	if err == nil {
		t.Fatal("Load without POSTGRES_DSN: want error")
	}
	if !strings.Contains(err.Error(), "POSTGRES_DSN is required") {
		t.Errorf("error %q does not mention POSTGRES_DSN", err)
	}
}

func TestLoad_ReportsAllProblemsAtOnce(t *testing.T) {
	clearEnv(t)
	t.Setenv("APP_ENV", "staging")
	t.Setenv("LOG_LEVEL", "loud")
	t.Setenv("HTTP_PORT", "http")
	t.Setenv("PUBLIC_URL", "stream.example.com")
	t.Setenv("SHUTDOWN_TIMEOUT", "soon")
	t.Setenv("POSTGRES_MAX_CONNS", "many")

	_, err := Load("")
	if err == nil {
		t.Fatal("want error")
	}

	for _, want := range []string{
		"POSTGRES_DSN", "APP_ENV", "LOG_LEVEL", "HTTP_PORT", "PUBLIC_URL", "SHUTDOWN_TIMEOUT", "POSTGRES_MAX_CONNS",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s:\n%s", want, err)
		}
	}
}

func TestLoad_MaxConnsAtLeastTwo(t *testing.T) {
	clearEnv(t)
	t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")
	t.Setenv("POSTGRES_MAX_CONNS", "1")
	t.Setenv("POSTGRES_MIN_CONNS", "0")

	_, err := Load("")
	if err == nil {
		t.Fatal("POSTGRES_MAX_CONNS=1: want error")
	}
	if !strings.Contains(err.Error(), "POSTGRES_MAX_CONNS") || !strings.Contains(err.Error(), ">= 2") {
		t.Errorf("error %q does not explain the POSTGRES_MAX_CONNS minimum", err)
	}

	t.Setenv("POSTGRES_MAX_CONNS", "2")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("POSTGRES_MAX_CONNS=2: %v", err)
	}
	if cfg.Postgres.MaxConns != 2 {
		t.Errorf("MaxConns = %d, want 2", cfg.Postgres.MaxConns)
	}
}

func TestLoad_EnvFile(t *testing.T) {
	clearEnv(t)
	t.Setenv("HTTP_PORT", "7000") // уже заданная переменная важнее .env

	path := filepath.Join(t.TempDir(), ".env")
	content := "POSTGRES_DSN=postgres://u:p@localhost:5432/fromfile\nHTTP_PORT=6000\nLOG_LEVEL=warn\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	// godotenv выставляет переменные в окружение процесса; прежние значения
	// вернёт t.Setenv из clearEnv — он запомнил их для всех ключей.

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Postgres.DSN != "postgres://u:p@localhost:5432/fromfile" {
		t.Errorf("DSN = %q, want value from .env", cfg.Postgres.DSN)
	}
	if cfg.HTTP.Port != "7000" {
		t.Errorf("HTTP_PORT = %q, want process env to win over .env", cfg.HTTP.Port)
	}
	if cfg.App.LogLevel != "warn" {
		t.Errorf("LOG_LEVEL = %q, want warn", cfg.App.LogLevel)
	}
}

func TestLoad_MissingEnvFileIsNotAnError(t *testing.T) {
	clearEnv(t)
	t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")

	if _, err := Load(filepath.Join(t.TempDir(), "absent.env")); err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func TestHTTPPortFromEnv(t *testing.T) {
	clearEnv(t)
	if got := HTTPPortFromEnv(); got != DefaultHTTPPort {
		t.Errorf("default = %q, want %q", got, DefaultHTTPPort)
	}

	t.Setenv("HTTP_PORT", "9123")
	if got := HTTPPortFromEnv(); got != "9123" {
		t.Errorf("got %q, want 9123", got)
	}
}

func TestLoad_PublicOrigin(t *testing.T) {
	tests := []struct {
		url, origin string
		secure      bool
	}{
		{"", "", false},
		{"http://localhost:8080", "http://localhost:8080", false},
		{"https://Stream.Example.com/app/", "https://stream.example.com", true},
		{"https://example.com:443", "https://example.com", true},
		{"http://example.com:80/", "http://example.com", false},
		{"https://example.com:8443", "https://example.com:8443", true},
	}
	for _, tt := range tests {
		clearEnv(t)
		t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")
		t.Setenv("PUBLIC_URL", tt.url)

		cfg, err := Load("")
		if err != nil {
			t.Fatalf("PUBLIC_URL=%q: %v", tt.url, err)
		}
		if cfg.HTTP.PublicOrigin != tt.origin || cfg.HTTP.SecureCookies() != tt.secure {
			t.Errorf("PUBLIC_URL=%q: origin %q secure %v, want %q %v",
				tt.url, cfg.HTTP.PublicOrigin, cfg.HTTP.SecureCookies(), tt.origin, tt.secure)
		}
	}
}

func TestLoad_ProdRequiresHTTPSPublicURL(t *testing.T) {
	for _, tt := range []struct{ url, want string }{
		{"", "PUBLIC_URL is required in prod"},
		{"http://stream.example.com", "must be https in prod"},
	} {
		clearEnv(t)
		t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")
		t.Setenv("APP_ENV", "prod")
		t.Setenv("PUBLIC_URL", tt.url)

		_, err := Load("")
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("prod with PUBLIC_URL=%q: error %v, want %q", tt.url, err, tt.want)
		}
	}
}

// testTURNSecret — секрет для тестов; не должен попадать в текст ошибок.
const testTURNSecret = "s3cr3t-turn-value-0123456789abcdef"

func TestLoad_ICE(t *testing.T) {
	clearEnv(t)
	t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")
	t.Setenv("APP_ENV", "prod")
	t.Setenv("PUBLIC_URL", "https://stream.example.com")
	t.Setenv("STUN_URLS", " stun:turn.example.com:3478 ,, stuns:[2001:db8::1]:5349")
	t.Setenv("TURN_URLS", "turn:turn.example.com:3478?transport=udp,turn:turn.example.com:3478?transport=tcp,"+
		"turns:turn.example.com:5349?transport=tcp,turn:192.0.2.10")
	t.Setenv("TURN_SECRET", testTURNSecret)
	t.Setenv("TURN_TTL", "12h")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.ICE.STUNURLs) != 2 || cfg.ICE.STUNURLs[0] != "stun:turn.example.com:3478" ||
		len(cfg.ICE.TURNURLs) != 4 || !cfg.ICE.TURNEnabled() || cfg.ICE.TURNTTL != 12*time.Hour {
		t.Errorf("ICE = %+v", cfg.ICE)
	}
}

func TestLoad_ICEProblems(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"urls without secret", map[string]string{"TURN_URLS": "turn:turn.example.com"}, []string{"TURN_SECRET is empty"}},
		{"secret without urls", map[string]string{"TURN_SECRET": testTURNSecret}, []string{"TURN_URLS is empty"}},
		{"bad schemes", map[string]string{
			"STUN_URLS":   "turn:turn.example.com,stun:",
			"TURN_URLS":   "stun:turn.example.com,https://turn.example.com,turn:,turn:host:0,turn:host?transport=sctp,turn:user@host,turns:host:5349?transport=udp",
			"TURN_SECRET": testTURNSecret,
		}, []string{
			`STUN_URLS: "turn:turn.example.com"`, `STUN_URLS: "stun:"`,
			`TURN_URLS: "stun:turn.example.com"`, `TURN_URLS: "https://turn.example.com"`, `TURN_URLS: "turn:"`,
			`TURN_URLS: "turn:host:0"`, `TURN_URLS: "turn:host?transport=sctp"`, `TURN_URLS: "turn:user@host"`,
			`TURN_URLS: "turns:host:5349?transport=udp"`,
		}},
		{"stun query", map[string]string{"STUN_URLS": "stun:host?transport=udp"}, []string{"STUN_URLS"}},
		{"bad ipv6", map[string]string{"STUN_URLS": "stun:2001:db8::1,stun:[2001:db8::1"}, []string{
			`STUN_URLS: "stun:2001:db8::1"`, `STUN_URLS: "stun:[2001:db8::1"`,
		}},
		{"ttl too short", map[string]string{"TURN_TTL": "9m59s"}, []string{"TURN_TTL"}},
		{"ttl too long", map[string]string{"TURN_TTL": "24h1s"}, []string{"TURN_TTL"}},
		{"ttl not a duration", map[string]string{"TURN_TTL": "soon"}, []string{"TURN_TTL"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			_, err := Load("")
			if err == nil {
				t.Fatal("want error")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error does not mention %s:\n%s", want, err)
				}
			}
			if strings.Contains(err.Error(), testTURNSecret) {
				t.Errorf("error leaks TURN_SECRET:\n%s", err)
			}
		})
	}
}

func TestLoad_ICETTLBounds(t *testing.T) {
	for _, ttl := range []string{"10m", "24h"} {
		clearEnv(t)
		t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")
		t.Setenv("TURN_TTL", ttl)
		if _, err := Load(""); err != nil {
			t.Errorf("TURN_TTL=%s: %v", ttl, err)
		}
	}
}

func TestLoad_ICESecretLength(t *testing.T) {
	const short = "short-turn-secret-value"
	set := func(env string) {
		clearEnv(t)
		t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")
		t.Setenv("APP_ENV", env)
		t.Setenv("PUBLIC_URL", "https://stream.example.com")
		t.Setenv("TURN_URLS", "turn:turn.example.com:3478?transport=udp")
		t.Setenv("TURN_SECRET", short)
	}

	// В dev короткий секрет допустим.
	set(EnvDev)
	if _, err := Load(""); err != nil {
		t.Errorf("dev with short secret: %v", err)
	}

	set(EnvProd)
	_, err := Load("")
	if err == nil || !strings.Contains(err.Error(), "TURN_SECRET is too short") {
		t.Fatalf("prod with short secret: %v", err)
	}
	if strings.Contains(err.Error(), short) {
		t.Errorf("error leaks TURN_SECRET:\n%s", err)
	}

	// Без TURN вовсе prod стартует: секрет не обязателен.
	clearEnv(t)
	t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")
	t.Setenv("APP_ENV", EnvProd)
	t.Setenv("PUBLIC_URL", "https://stream.example.com")
	if _, err := Load(""); err != nil {
		t.Errorf("prod without TURN: %v", err)
	}
}

func TestLoad_RateLimit(t *testing.T) {
	set := func(enabled, hops, keys string) {
		clearEnv(t)
		t.Setenv("POSTGRES_DSN", "postgres://u:p@localhost:5432/db")
		t.Setenv("RATE_LIMIT_ENABLED", enabled)
		t.Setenv("TRUSTED_PROXY_HOPS", hops)
		t.Setenv("RATE_LIMIT_MAX_KEYS", keys)
	}

	set("false", "0", "100")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := (RateLimit{Enabled: false, TrustedProxyHops: 0, MaxKeys: 100}); cfg.RateLimit != want {
		t.Errorf("RateLimit = %+v, want %+v", cfg.RateLimit, want)
	}

	set("true", "2", "1000000")
	if cfg, err = Load(""); err != nil || cfg.RateLimit.TrustedProxyHops != 2 || cfg.RateLimit.MaxKeys != 1_000_000 {
		t.Fatalf("hops 2, max keys 1e6: %+v, %v", cfg, err)
	}

	set("maybe", "-1", "99")
	_, err = Load("")
	if err == nil {
		t.Fatal("invalid rate limit settings accepted")
	}
	for _, want := range []string{"RATE_LIMIT_ENABLED", "TRUSTED_PROXY_HOPS", "RATE_LIMIT_MAX_KEYS"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s:\n%s", want, err)
		}
	}

	set("1", "many", "lots")
	_, err = Load("")
	if err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXY_HOPS") || !strings.Contains(err.Error(), "RATE_LIMIT_MAX_KEYS") {
		t.Fatalf("non-integer settings: %v", err)
	}

	set("true", "11", "1000001")
	if _, err = Load(""); err == nil {
		t.Fatal("too large hops and max keys accepted")
	}
}

func TestHTTP_BaseURL(t *testing.T) {
	for _, tc := range []struct {
		h    HTTP
		want string
	}{
		{HTTP{Port: "8080", PublicURL: "https://stream.example.com/"}, "https://stream.example.com"},
		{HTTP{Port: "8080", PublicURL: "https://stream.example.com"}, "https://stream.example.com"},
		// dev без PUBLIC_URL — всё равно абсолютный адрес.
		{HTTP{Port: "9090"}, "http://localhost:9090"},
	} {
		if got := tc.h.BaseURL(); got != tc.want {
			t.Errorf("BaseURL(%+v) = %q, want %q", tc.h, got, tc.want)
		}
	}
}
