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
	"net"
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
	App       App
	HTTP      HTTP
	Postgres  Postgres
	ICE       ICE
	RateLimit RateLimit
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

// BaseURL — абсолютный внешний адрес сервиса для ссылок (гостевая ссылка
// <BaseURL>/g/<токен>): PUBLIC_URL, а без него (только dev — в prod он
// обязателен) — http://localhost:<HTTP_PORT>. Без завершающего «/».
func (h HTTP) BaseURL() string {
	if h.PublicURL != "" {
		return strings.TrimRight(h.PublicURL, "/")
	}
	return "http://localhost:" + h.Port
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

// ICE — адреса STUN/TURN и секрет coturn для GET /api/calls/ice.
type ICE struct {
	// STUNURLs — адреса stun:/stuns: через запятую (STUN_URLS). По умолчанию
	// пусто: публичный STUN не зашит, чтобы закрытый мессенджер не сообщал
	// IP участников стороннему сервису.
	STUNURLs []string
	// TURNURLs — адреса turn:/turns: через запятую (TURN_URLS); задаются
	// вместе с TURNSecret.
	TURNURLs []string
	// TURNSecret — общий секрет с coturn (use-auth-secret). Пусто — TURN
	// выключен, звонки работают только при прямой связности.
	TURNSecret string
	// TURNTTL — срок временных учётных данных TURN (10m–24h).
	TURNTTL time.Duration
}

// TURNEnabled сообщает, настроен ли TURN.
func (i ICE) TURNEnabled() bool { return i.TURNSecret != "" }

// Пределы ICE.
const (
	minTURNTTL           = 10 * time.Minute
	maxTURNTTL           = 24 * time.Hour
	minProdTURNSecretLen = 32
)

// RateLimit — лимиты частоты запросов (числа политик — константы в
// transport/http/middleware, здесь только переключатель, прокси и память).
type RateLimit struct {
	// Enabled — включены ли лимиты (RATE_LIMIT_ENABLED, по умолчанию true).
	Enabled bool
	// TrustedProxyHops — сколько доверенных прокси перед сервисом
	// (TRUSTED_PROXY_HOPS): адрес клиента — элемент X-Forwarded-For с этим
	// номером справа; по нему же RealIP библиотеки выставляет RemoteAddr и
	// адрес в access-логе. В Coolify — 1 (Traefik), за Cloudflare — 2; 0 — без
	// прокси, адрес соединения (только для разработки).
	TrustedProxyHops int
	// MaxKeys — предел ключей в каждом хранилище по адресу и логину
	// (RATE_LIMIT_MAX_KEYS); хранилища по пользователю — MaxUserKeys.
	MaxKeys int
}

// MaxUserKeys — предел ключей в хранилищах лимитов по пользователю:
// пользователей мало, поэтому меньше и не настраивается.
const MaxUserKeys = 2000

// Пределы лимитов частоты.
const (
	maxTrustedProxyHops = 10
	minRateLimitKeys    = 100
	maxRateLimitKeys    = 1_000_000
)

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
		ICE: ICE{
			STUNURLs:   p.list("STUN_URLS"),
			TURNURLs:   p.list("TURN_URLS"),
			TURNSecret: p.str("TURN_SECRET", ""),
			TURNTTL:    p.duration("TURN_TTL", 6*time.Hour),
		},
		RateLimit: RateLimit{
			Enabled:          p.bool("RATE_LIMIT_ENABLED", true),
			TrustedProxyHops: p.int("TRUSTED_PROXY_HOPS", 1),
			MaxKeys:          p.int("RATE_LIMIT_MAX_KEYS", 10000),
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

	c.validateICE(p)

	if h := c.RateLimit.TrustedProxyHops; h < 0 || h > maxTrustedProxyHops {
		p.add(fmt.Sprintf("TRUSTED_PROXY_HOPS: %d must be between 0 and %d", h, maxTrustedProxyHops))
	}
	if k := c.RateLimit.MaxKeys; k < minRateLimitKeys || k > maxRateLimitKeys {
		p.add(fmt.Sprintf("RATE_LIMIT_MAX_KEYS: %d must be between %d and %d", k, minRateLimitKeys, maxRateLimitKeys))
	}
}

// validateICE проверяет адреса STUN/TURN, согласованность TURN_URLS и
// TURN_SECRET и срок. Значение секрета в текст ошибок не попадает. Секрет
// не обязателен ни в dev, ни в prod: без coturn звонки работают при прямой
// связности.
func (c *Config) validateICE(p *parser) {
	for _, u := range c.ICE.STUNURLs {
		if !validICEURL(u, "stun", "stuns") {
			p.add(fmt.Sprintf("STUN_URLS: %q must be stun:host[:port] or stuns:host[:port]", u))
		}
	}
	for _, u := range c.ICE.TURNURLs {
		if !validICEURL(u, "turn", "turns") {
			p.add(fmt.Sprintf("TURN_URLS: %q must be turn:host[:port][?transport=udp|tcp] "+
				"or turns:host[:port][?transport=tcp]", u))
		}
	}

	switch {
	case len(c.ICE.TURNURLs) > 0 && c.ICE.TURNSecret == "":
		p.add("TURN_URLS is set, but TURN_SECRET is empty: set both or neither")
	case len(c.ICE.TURNURLs) == 0 && c.ICE.TURNSecret != "":
		p.add("TURN_SECRET is set, but TURN_URLS is empty: set both or neither")
	}
	if c.App.Env == EnvProd && c.ICE.TURNSecret != "" && len(c.ICE.TURNSecret) < minProdTURNSecretLen {
		p.add(fmt.Sprintf("TURN_SECRET is too short for prod: must be at least %d characters", minProdTURNSecretLen))
	}

	if c.ICE.TURNTTL < minTURNTTL || c.ICE.TURNTTL > maxTURNTTL {
		p.add(fmt.Sprintf("TURN_TTL: %s must be between %s and %s", c.ICE.TURNTTL, minTURNTTL, maxTURNTTL))
	}
}

// validICETransport проверяет «?transport=…» адреса: у stun:/stuns: его нет
// (RFC 7064), у turn: — udp или tcp, у turns: — только tcp (TURN поверх DTLS
// браузеры не поддерживают).
func validICETransport(scheme, query string) bool {
	switch scheme {
	case "turn":
		return query == "transport=udp" || query == "transport=tcp"
	case "turns":
		return query == "transport=tcp"
	}
	return false
}

// validICEURL проверяет адрес STUN/TURN (RFC 7064, RFC 7065):
// «схема:хост[:порт]», у TURN — ещё необязательный «?transport=…»
// (validICETransport).
// Хост — имя или IP (IPv6 в квадратных скобках), без пути и учётных данных.
func validICEURL(raw, plain, secure string) bool {
	scheme, rest, ok := strings.Cut(raw, ":")
	if !ok || (scheme != plain && scheme != secure) {
		return false
	}
	hostport, query, hasQuery := strings.Cut(rest, "?")
	if hasQuery && !validICETransport(scheme, query) {
		return false
	}
	if hostport == "" || strings.ContainsAny(hostport, "/@ \t") {
		return false
	}

	var host string
	if h, port, err := net.SplitHostPort(hostport); err == nil {
		n, perr := strconv.Atoi(port)
		if perr != nil || n < 1 || n > 65535 {
			return false
		}
		host = h
	} else {
		bracketed := strings.HasPrefix(hostport, "[") && strings.HasSuffix(hostport, "]")
		if strings.ContainsAny(hostport, ":[]") && !bracketed {
			// «host:», «a:b:c» без скобок, непарные скобки — не адрес.
			return false
		}
		host = strings.TrimSuffix(strings.TrimPrefix(hostport, "["), "]")
	}
	if host == "" {
		return false
	}
	if strings.Contains(host, ":") {
		return net.ParseIP(host) != nil
	}
	return true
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

// list читает список через запятую: пробелы по краям и пустые элементы
// отбрасываются. Нет переменной — nil.
func (p *parser) list(key string) []string {
	raw := p.str(key, "")
	if raw == "" {
		return nil
	}
	var out []string
	for item := range strings.SplitSeq(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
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

func (p *parser) int(key string, def int) int {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		p.add(fmt.Sprintf("%s: %q is not an integer", key, raw))
		return def
	}
	return v
}

// bool читает true/false (и 1/0, как strconv.ParseBool).
func (p *parser) bool(key string, def bool) bool {
	raw := p.str(key, "")
	if raw == "" {
		return def
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		p.add(fmt.Sprintf("%s: %q is not a boolean (true or false)", key, raw))
		return def
	}
	return v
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
