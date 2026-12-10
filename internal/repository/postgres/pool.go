// Package postgres — хранилище в PostgreSQL: пул соединений, миграции и
// (с этапа 1) репозитории пользователей, сессий, инвайтов, чатов и сообщений.
//
// Репозитории реализуют порты, объявленные в internal/domain, и возвращают
// доменные ошибки (см. errors.go) — ошибки pgx наружу пакета не выходят.
package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"
	"github.com/arrowwhi/infrastructure/connections/postgres/migrate"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/migrations"
)

const (
	// applicationName видно в pg_stat_activity: база общая с другими проектами.
	applicationName = "messenger-stream"
	// connectTimeout — предел на установку одного соединения, чтобы недоступная
	// база давала ошибку, а не вечное ожидание.
	connectTimeout = 5 * time.Second
)

// Pool — пул соединений инфраструктуры; псевдоним, чтобы остальным пакетам
// сервиса не импортировать infrastructure напрямую.
type Pool = infrapg.Pool

// NewPool поднимает пул и сразу проверяет соединение: падать на старте
// понятнее, чем отдавать 500 на первом же запросе.
//
// Трейсинг и метрики выключены (их в сервисе нет); включён только лог
// медленных запросов — он пишет текст SQL без аргументов.
//
// application_name и connect_timeout выставляются хуком перед каждым
// подключением: при заданном DSN infrastructure передаёт его в pgx как есть
// и свои поля ApplicationName/ConnectTimeout не применяет.
func NewPool(ctx context.Context, cfg config.Postgres) (*Pool, error) {
	// Есть ли явный таймаут, решаем по исходному DSN, а не внутри хука:
	// pgxpool (v5.10) до вызова BeforeConnect сам подставляет 2 минуты, если
	// таймаут не задан, и хук уже не может отличить «не задан» от «задан».
	explicitTimeout, err := hasExplicitConnectTimeout(cfg.DSN)
	if err != nil {
		return nil, err
	}

	poolCfg := infrapg.DefaultConfig()
	poolCfg.DSN = cfg.DSN
	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinConns = cfg.MinConns
	poolCfg.TracingEnabled = false
	poolCfg.MetricsEnabled = false
	poolCfg.SlowQueryLog = cfg.SlowQueryThreshold > 0
	poolCfg.SlowQueryThreshold = cfg.SlowQueryThreshold

	pool, err := infrapg.New(ctx, poolCfg,
		infrapg.WithServiceName(applicationName),
		infrapg.WithBeforeConnect(connDefaults(!explicitTimeout)),
	)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}

	return pool, nil
}

// hasExplicitConnectTimeout сообщает, задан ли таймаут подключения в DSN
// (connect_timeout в URL-форме или в форме key=value) или в PGCONNECT_TIMEOUT.
// Ошибки pgx при разборе не содержат пароля.
func hasExplicitConnectTimeout(dsn string) (bool, error) {
	cc, err := pgx.ParseConfig(dsn)
	if err != nil {
		return false, fmt.Errorf("parse POSTGRES_DSN: %w", err)
	}
	return cc.ConnectTimeout > 0, nil
}

// connDefaults возвращает хук BeforeConnect, который дополняет настройки
// соединения значениями сервиса. pgxpool передаёт в хук копию конфига, уже
// с подставленным им таймаутом по умолчанию (2 минуты), поэтому таймаут
// перезаписывается безусловно, когда в DSN его не задали (setTimeout).
// application_name ставится, только если его нет в DSN.
func connDefaults(setTimeout bool) func(context.Context, *pgx.ConnConfig) error {
	return func(_ context.Context, cc *pgx.ConnConfig) error {
		if cc.RuntimeParams == nil {
			cc.RuntimeParams = make(map[string]string)
		}
		if _, ok := cc.RuntimeParams["application_name"]; !ok {
			cc.RuntimeParams["application_name"] = applicationName
		}
		if setTimeout {
			cc.ConnectTimeout = connectTimeout
		}
		return nil
	}
}

// Migrate применяет встроенные миграции под advisory-блокировкой.
// Повторный запуск на актуальной схеме ничего не меняет.
//
// Блокировка берётся без ожидания: если миграции уже выполняет другой
// экземпляр, возвращается ошибка (infrapg.ErrLockNotAcquired). Пока блокировка
// удерживается, goose нужно второе соединение из пула — поэтому пул не меньше
// двух соединений (это проверяет config).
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
