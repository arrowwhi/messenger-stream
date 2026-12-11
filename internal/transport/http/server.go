// Package http — HTTP-транспорт: сборка сервера инфраструктуры и маршруты.
//
// Сервер (github.com/arrowwhi/infrastructure/http/server, chi) уже содержит
// Recoverer, RequestID, RealIP, access-лог, /healthz и /ready и останавливается
// по SIGINT/SIGTERM. Здесь — только настройки и регистрация маршрутов сервиса.
package http

import (
	"context"
	"fmt"
	"time"

	httpserver "github.com/arrowwhi/infrastructure/http/server"
	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
)

// Timeouts — таймауты HTTP-сервера.
//
// WebSocket после апгрейда живёт вне Read/Write/Idle: при захвате соединения
// (Hijack) http.Server снимает дедлайны, дальше за соединением следит
// библиотека WebSocket. Shutdown — общий бюджет остановки: сначала HTTP-сервер
// дожидается текущих запросов, затем в пределах того же срока выполняются
// хуки остановки (закрытие WebSocket-соединений).
type Timeouts struct {
	Read       time.Duration
	ReadHeader time.Duration
	Write      time.Duration
	Idle       time.Duration
	Shutdown   time.Duration
}

// DefaultTimeouts — таймауты для работы сервиса; shutdown берётся из конфигурации.
func DefaultTimeouts(shutdown time.Duration) Timeouts {
	return Timeouts{
		Read:       15 * time.Second,
		ReadHeader: 10 * time.Second,
		Write:      30 * time.Second,
		Idle:       120 * time.Second,
		Shutdown:   shutdown,
	}
}

// NewServer собирает HTTP-сервер инфраструктуры. trustedProxyHops — число
// доверенных прокси перед сервисом (TRUSTED_PROXY_HOPS): по нему RealIP
// библиотеки берёт адрес клиента для r.RemoteAddr и access-лога из
// X-Forwarded-For (элемент с этим номером справа), при 0 RemoteAddr не
// меняется. checks — общий реестр проверок зависимостей, его результат
// отдаёт /ready. shutdownHooks
// вызываются по порядку после остановки HTTP-сервера; их ошибки сервер
// только пишет в лог.
func NewServer(
	cfg config.HTTP,
	timeouts Timeouts,
	trustedProxyHops int,
	checks *health.Registry,
	shutdownHooks ...func(context.Context) error,
) (*httpserver.Server, error) {
	opts := make([]httpserver.Option, 0, len(shutdownHooks)+1)
	opts = append(opts, httpserver.WithHealthRegistry(checks))
	for _, hook := range shutdownHooks {
		opts = append(opts, httpserver.WithShutdownHook(hook))
	}

	srv, err := httpserver.New(httpserver.Config{
		Host:              cfg.Host,
		Port:              cfg.Port,
		ReadTimeout:       timeouts.Read,
		ReadHeaderTimeout: timeouts.ReadHeader,
		WriteTimeout:      timeouts.Write,
		IdleTimeout:       timeouts.Idle,
		ShutdownTimeout:   timeouts.Shutdown,
		// В телах запросов и ответов будут пароли и переписка — в лог их не пишем.
		DisableBodyLogging: true,
		// Адрес клиента — из X-Forwarded-For с учётом числа прокси; True-Client-IP
		// и X-Real-IP, которые Traefik пропускает от клиента, не читаются.
		TrustedProxyHops: trustedProxyHops,
		// Метрики, pprof, Swagger, HTTP/3 и TLS не нужны: TLS снимает прокси Coolify.
		MetricsEnabled:   false,
		PprofEnabled:     false,
		IsSwaggerEnabled: false,
		HTTP3Enabled:     false,
	}, opts...)
	if err != nil {
		return nil, fmt.Errorf("create http server: %w", err)
	}

	return srv, nil
}
