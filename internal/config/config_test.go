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
