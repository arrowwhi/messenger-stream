//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
)

// startPostgres поднимает чистый PostgreSQL 17 в контейнере и возвращает DSN.
func startPostgres(t *testing.T) string {
	t.Helper()
	ctx := context.Background()

	container, err := tcpostgres.Run(ctx, "postgres:17-alpine",
		tcpostgres.WithDatabase("stream"),
		tcpostgres.WithUsername("stream"),
		tcpostgres.WithPassword("stream"),
		testcontainers.WithWaitStrategy(
			// Образ перезапускает сервер после инициализации, поэтому строка
			// о готовности появляется дважды.
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(90*time.Second),
		),
	)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}

	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	return dsn
}

func TestMigrate_CleanDatabaseAndIdempotent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	dsn := startPostgres(t)

	pool, err := postgres.NewPool(ctx, config.Postgres{DSN: dsn, MaxConns: 2, MinConns: 0})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	defer pool.Close()

	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("first Migrate on clean database: %v", err)
	}

	first, err := postgres.SchemaVersion(ctx, pool)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if first < 1 {
		t.Fatalf("schema version after Migrate = %d, want >= 1", first)
	}

	// Повторный старт сервиса прогоняет миграции снова — это не должно ничего менять.
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}

	second, err := postgres.SchemaVersion(ctx, pool)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if second != first {
		t.Errorf("schema version changed on re-run: %d -> %d", first, second)
	}

	if err := pool.Healthcheck(ctx); err != nil {
		t.Errorf("Healthcheck after migrations: %v", err)
	}
}

func TestNewPool_SetsApplicationNameWithDSN(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	dsn := startPostgres(t) // DSN без application_name

	pool, err := postgres.NewPool(ctx, config.Postgres{DSN: dsn, MaxConns: 2, MinConns: 0})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	defer pool.Close()

	var name string
	if err := pool.Raw().QueryRow(ctx, "SELECT current_setting('application_name')").Scan(&name); err != nil {
		t.Fatalf("query application_name: %v", err)
	}
	if name != "messenger-stream" {
		t.Errorf("application_name = %q, want messenger-stream", name)
	}
}
