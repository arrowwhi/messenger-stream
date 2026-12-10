// Package app собирает зависимости вручную и запускает сервис.
//
// Порядок: конфиг → логгер → пул PostgreSQL → миграции → проверки здоровья →
// HTTP-сервер и маршруты. Остановка: сервер инфраструктуры ловит SIGINT/SIGTERM,
// дожидается текущих запросов (SHUTDOWN_TIMEOUT), затем закрывается пул.
// Новые зависимости (репозитории, usecase, хаб WebSocket) добавляются сюда же
// явным кодом — без DI-контейнеров.
package app

import (
	"context"
	"fmt"

	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	transporthttp "github.com/arrowwhi/messenger-stream/internal/transport/http"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/web"
)

const serviceName = "messenger-stream"

// Значения прошиваются линкером через -ldflags -X (Makefile, Dockerfile).
var (
	version   = "dev"
	commit    = "none"
	buildTime = "unknown"
)

// Version — строка версии для логов и подкоманды version.
func Version() string {
	return fmt.Sprintf("%s (%s, built %s)", version, commit, buildTime)
}

// Run поднимает сервис и блокируется до сигнала остановки или отмены ctx.
func Run(ctx context.Context, envFile string) error {
	cfg, err := config.Load(envFile)
	if err != nil {
		return err
	}

	logger.Init(logger.Config{
		Service: serviceName,
		Version: version,
		Env:     cfg.App.Env,
		Level:   cfg.App.LogLevel,
		Pretty:  !cfg.App.IsProd(),
	})

	logger.Info(ctx).
		Str("commit", commit).
		Str("build_time", buildTime).
		Str("addr", cfg.HTTP.Host+":"+cfg.HTTP.Port).
		Msg("starting messenger-stream")

	// --- инфраструктура ---
	pool, err := postgres.NewPool(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}
	if schema, err := postgres.SchemaVersion(ctx, pool); err == nil {
		logger.Info(ctx).Int64("schema_version", schema).Msg("migrations applied")
	}

	checks := health.New()
	checks.Register("postgres", pool.Healthcheck)

	// --- репозитории, usecase: появятся с этапа 1 ---

	// --- http ---
	srv, err := transporthttp.NewServer(cfg.HTTP, cfg.App.ShutdownTimeout, checks)
	if err != nil {
		return err
	}

	spa := handler.NewSPA(web.Dist())
	if !spa.Built() {
		logger.Warn(ctx).Msg("frontend is not embedded (web/dist is empty): serving a stub page")
	}

	transporthttp.RegisterRoutes(srv.Router(), transporthttp.RouterDeps{SPA: spa})

	// --- запуск ---
	if err := srv.Run(ctx); err != nil {
		return fmt.Errorf("run http server: %w", err)
	}

	logger.Info(ctx).Msg("messenger-stream stopped")

	return nil
}
