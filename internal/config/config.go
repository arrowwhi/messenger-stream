// Package config собирает конфигурацию сервиса из переменных окружения.
//
// Источник один — окружение процесса; для локальной разработки его дополняет
// файл .env (godotenv), который не перекрывает уже заданные переменные.
// Отсюда настройки переводятся в конфиги пакетов github.com/arrowwhi/infrastructure
// (это делает internal/app), поэтому имена переменных — свои, а не библиотеки.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"

	"github.com/arrowwhi/messenger-stream/internal/pkg/weborigin"
)

// Окружения сервиса.
const (
	EnvDev  = "dev"
	EnvProd = "prod"
)

// Значения по умолчанию, которые нужны и вне Load (подкоманда healthcheck).
const (
	DefaultHTTPHost = "0.0.0.0"
	DefaultHTTPPort = "8080"
)

type Config struct {
	App      App
	HTTP     HTTP
	Postgres Postgres
}

type App struct {
	// Env — dev или prod: в dev логи читаемые, в prod — JSON.
	Env      string
	LogLevel string
	// ShutdownTimeout — сколько ждать завершения текущих запросов при остановке.
	ShutdownTimeout time.Duration
}

func (a App) IsProd() bool { return a.Env == EnvProd }

type HTTP struct {
	Host string
	Port string
	// PublicURL — внешний адрес сервиса (https://…). В prod обязателен и должен
	// быть https; в dev может быть пустым.
	PublicURL string
	// PublicOrigin — origin PUBLIC_URL («схема://хост[:порт]», нижний регистр,
	// без порта по умолчанию — weborigin.Normalize) для проверки
	// заголовка Origin; пусто, если PUBLIC_URL не задан (dev: Origin сверяется
	// с Host запроса).
	PublicOrigin string
}

// SecureCookies сообщает, ставить ли флаг Secure у cookie: да, если
// PUBLIC_URL начинается с https.
func (h HTTP) SecureCookies() bool {
	return strings.HasPrefix(h.PublicOrigin, "https://")
}

type Postgres struct {
	DSN      string
	MaxConns int32
	MinConns int32
	// SlowQueryThreshold — запросы дольше порога пишутся в лог (только текст SQL,
	// без аргументов); 0 выключает.
	SlowQueryThreshold time.Duration
}

// Load читает .env (если путь задан и файл есть) и собирает конфиг из окружения.
// Отсутствие .env — не ошибка: в контейнере переменные приходят снаружи.
// Все ошибки разбора и проверки возвращаются одним сообщением, чтобы их можно
// было исправить за один раз.
func Load(envFile string) (*Config, error) {
	if envFile != "" {
		if err := godotenv.Load(envFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("load env file %q: %w", envFile, err)
		}
	}

	p := &parser{}
	cfg := &Config{
		App: App{
			Env:             p.str("APP_ENV", EnvDev),
			LogLevel:        p.str("LOG_LEVEL", "info"),
			ShutdownTimeout: p.duration("SHUTDOWN_TIMEOUT", 15*time.Second),
		},
		HTTP: HTTP{
			Host:      p.str("HTTP_HOST", DefaultHTTPHost),
			Port:      p.str("HTTP_PORT", DefaultHTTPPort),
			PublicURL: strings.TrimSuffix(p.str("PUBLIC_URL", ""), "/"),
		},
		Postgres: Postgres{
			DSN: p.str("POSTGRES_DSN", ""),
			// Пул маленький: база общая с другими проектами, а нагрузка — пара десятков человек.
			MaxConns:           p.int32("POSTGRES_MAX_CONNS", 5),
			MinConns:           p.int32("POSTGRES_MIN_CONNS", 1),
			SlowQueryThreshold: p.duration("POSTGRES_SLOW_QUERY_THRESHOLD", 200*time.Millisecond),
		},
	}

	cfg.validate(p)

	if err := p.err(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// HTTPPortFromEnv возвращает порт HTTP-сервера без полной загрузки конфига:
// подкоманде healthcheck не нужны ни база, ни остальные переменные.
func HTTPPortFromEnv() string {
	if v := strings.TrimSpace(os.Getenv("HTTP_PORT")); v != "" {
		return v
	}
	return DefaultHTTPPort
}

func (c *Config) validate(p *parser) {
	if strings.TrimSpace(c.Postgres.DSN) == "" {
		p.add("POSTGRES_DSN is required")
	}

	switch c.App.Env {
	case EnvDev, EnvProd:
	default:
		p.add(fmt.Sprintf("APP_ENV: %q must be one of: dev, prod", c.App.Env))
	}

	switch c.App.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		p.add(fmt.Sprintf("LOG_LEVEL: %q must be one of: debug, info, warn, error", c.App.LogLevel))
	}

	if port, err := strconv.Atoi(c.HTTP.Port); err != nil || port < 1 || port > 65535 {
		p.add(fmt.Sprintf("HTTP_PORT: %q is not a valid port (1-65535)", c.HTTP.Port))
	}

	if c.HTTP.PublicURL != "" {
		if origin, ok := weborigin.Normalize(c.HTTP.PublicURL); ok {
			c.HTTP.PublicOrigin = origin
		} else {
			p.add(fmt.Sprintf("PUBLIC_URL: %q must be an absolute http(s) URL", c.HTTP.PublicURL))
		}
	}
	// В prod cookie сессии обязаны быть Secure, а Origin — сверяться с
	// настоящим внешним адресом.
	if c.App.Env == EnvProd {
		switch {
		case c.HTTP.PublicURL == "":
			p.add("PUBLIC_URL is required in prod")
		case !strings.HasPrefix(c.HTTP.PublicOrigin, "https://") && c.HTTP.PublicOrigin != "":
			p.add(fmt.Sprintf("PUBLIC_URL: %q must be https in prod", c.HTTP.PublicURL))
		}
	}

	if c.App.ShutdownTimeout <= 0 {
		p.add("SHUTDOWN_TIMEOUT must be positive")
	}

	// Миграции при старте держат одно соединение под advisory-блокировкой,
	// а goose нужно второе: с пулом из одного соединения старт зависнет.
	if c.Postgres.MaxConns < 2 {
		p.add(fmt.Sprintf("POSTGRES_MAX_CONNS: %d is too small, must be >= 2 "+
			"(migrations hold one connection for the advisory lock and need another)", c.Postgres.MaxConns))
	}
	if c.Postgres.MinConns < 0 || c.Postgres.MinConns > c.Postgres.MaxConns {
		p.add("POSTGRES_MIN_CONNS must be between 0 and POSTGRES_MAX_CONNS")
	}
}

// parser копит ошибки разбора и проверки, чтобы показать их все сразу,
// а не заставлять чинить переменные окружения по одной.
type parser struct {
	problems []string
}

func (p *parser) add(problem string) { p.problems = append(p.problems, problem) }

func (p *parser) str(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func (p *parser) int32(key string, def int32) int32 {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		p.add(fmt.Sprintf("%s: %q is not an integer", key, raw))
		return def
	}
	return int32(v)
}

func (p *parser) duration(key string, def time.Duration) time.Duration {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		p.add(fmt.Sprintf("%s: %q is not a duration (e.g. 10s, 1h)", key, raw))
		return def
	}
	return v
}

func (p *parser) err() error {
	if len(p.problems) == 0 {
		return nil
	}
	return errors.New("invalid configuration:\n  - " + strings.Join(p.problems, "\n  - "))
}
