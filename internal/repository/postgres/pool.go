// Package postgres — хранилище в PostgreSQL: пул соединений, миграции и
// (с этапа 1) репозитории пользователей, сессий, инвайтов, чатов и сообщений.
//
// Репозитории реализуют порты, объявленные в internal/domain, и возвращают
// доменные ошибки (см. errors.go) — ошибки pgx наружу пакета не выходят.
package postgres

import (
	"context"
	"fmt"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"
	"github.com/arrowwhi/infrastructure/connections/postgres/migrate"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/migrations"
)

// applicationName видно в pg_stat_activity: база общая с другими проектами.
const applicationName = "messenger-stream"

// Pool — пул соединений инфраструктуры; псевдоним, чтобы остальным пакетам
// сервиса не импортировать infrastructure напрямую.
type Pool = infrapg.Pool

// NewPool поднимает пул и сразу проверяет соединение: падать на старте
// понятнее, чем отдавать 500 на первом же запросе.
//
// Трейсинг и метрики выключены (их в сервисе нет); включён только лог
// медленных запросов — он пишет текст SQL без аргументов.
func NewPool(ctx context.Context, cfg config.Postgres) (*Pool, error) {
	poolCfg := infrapg.DefaultConfig()
	poolCfg.DSN = cfg.DSN
	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinConns = cfg.MinConns
	poolCfg.ApplicationName = applicationName
	poolCfg.TracingEnabled = false
	poolCfg.MetricsEnabled = false
	poolCfg.SlowQueryLog = cfg.SlowQueryThreshold > 0
	poolCfg.SlowQueryThreshold = cfg.SlowQueryThreshold

	pool, err := infrapg.New(ctx, poolCfg, infrapg.WithServiceName(applicationName))
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}

	return pool, nil
}

// Migrate применяет встроенные миграции под advisory-блокировкой.
// Повторный запуск на актуальной схеме ничего не меняет.
func Migrate(ctx context.Context, pool *Pool) error {
	if err := migrate.Up(ctx, pool, migrations.FS, "."); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

// SchemaVersion возвращает номер последней применённой миграции.
func SchemaVersion(ctx context.Context, pool *Pool) (int64, error) {
	version, err := migrate.Version(ctx, pool, migrations.FS, ".")
	if err != nil {
		return 0, fmt.Errorf("schema version: %w", err)
	}
	return version, nil
}
