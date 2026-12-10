// Package http — HTTP-транспорт: сборка сервера инфраструктуры и маршруты.
//
// Сервер (github.com/arrowwhi/infrastructure/http/server, chi) уже содержит
// Recoverer, RequestID, RealIP, access-лог, /healthz и /ready и останавливается
// по SIGINT/SIGTERM. Здесь — только настройки и регистрация маршрутов сервиса.
package http

import (
	"fmt"
	"time"

	httpserver "github.com/arrowwhi/infrastructure/http/server"
	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
)

// Таймауты соединения. WebSocket (этап 2) после апгрейда живёт вне этих
// таймаутов: соединение забирает библиотека и сама следит за ним пингами.
const (
	readTimeout       = 15 * time.Second
	readHeaderTimeout = 10 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 120 * time.Second
)

// NewServer собирает HTTP-сервер инфраструктуры. checks — общий реестр
// проверок зависимостей, его результат отдаёт /ready.
func NewServer(cfg config.HTTP, shutdownTimeout time.Duration, checks *health.Registry) (*httpserver.Server, error) {
	srv, err := httpserver.New(httpserver.Config{
		Host:              cfg.Host,
		Port:              cfg.Port,
		ReadTimeout:       readTimeout,
		ReadHeaderTimeout: readHeaderTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		ShutdownTimeout:   shutdownTimeout,
		// В телах запросов и ответов будут пароли и переписка — в лог их не пишем.
		DisableBodyLogging: true,
		// Метрики, pprof, Swagger, HTTP/3 и TLS не нужны: TLS снимает прокси Coolify.
		MetricsEnabled:   false,
		PprofEnabled:     false,
		IsSwaggerEnabled: false,
		HTTP3Enabled:     false,
	}, httpserver.WithHealthRegistry(checks))
	if err != nil {
		return nil, fmt.Errorf("create http server: %w", err)
	}

	return srv, nil
}
