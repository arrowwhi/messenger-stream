//go:build integration

package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
)

// authDB — мигрированная база в контейнере и репозитории доступа поверх неё.
type authDB struct {
	pool     *postgres.Pool
	users    *postgres.UserRepo
	sessions *postgres.SessionRepo
	invites  *postgres.InviteRepo
	tx       *postgres.Transactor
}

// newAuthDB поднимает PostgreSQL (startPostgres), применяет миграции и
// собирает репозитории. Пул на 10 соединений — для тестов гонок.
func newAuthDB(t *testing.T) *authDB {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	dsn := startPostgres(t)
	pool, err := postgres.NewPool(ctx, config.Postgres{DSN: dsn, MaxConns: 10, MinConns: 0})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return &authDB{
		pool:     pool,
		users:    postgres.NewUserRepo(pool),
		sessions: postgres.NewSessionRepo(pool),
		invites:  postgres.NewInviteRepo(pool),
		tx:       postgres.NewTransactor(pool),
	}
}

// authFixtureUser создаёт пользователя с заданными логином и именем.
func authFixtureUser(t *testing.T, db *authDB, login, name string) user.User {
	t.Helper()
	u, err := db.users.Create(context.Background(), user.User{Login: login, Name: name, PasswordHash: "$2a$04$fixture"})
	if err != nil {
		t.Fatalf("create user %s: %v", login, err)
	}
	return u
}

// authFixtureInvite создаёт активный инвайт автора с кодом из номера.
func authFixtureInvite(t *testing.T, db *authDB, createdBy int64, n int) user.Invite {
	t.Helper()
	inv, err := db.invites.Create(context.Background(), createdBy, authFixtureCode(n))
	if err != nil {
		t.Fatalf("create invite %d: %v", n, err)
	}
	return inv
}

// authFixtureCode — код инвайта, удовлетворяющий CHECK схемы.
func authFixtureCode(n int) string {
	return fmt.Sprintf("fixture-invite-%06d", n)
}

// authFixtureSession создаёт сессию пользователя с заданным сроком.
func authFixtureSession(t *testing.T, db *authDB, userID int64, n byte, lastSeen, expires time.Time) user.Session {
	t.Helper()
	hash := make([]byte, 32)
	hash[0], hash[31] = n, byte(userID)
	s, err := db.sessions.Create(context.Background(), user.Session{
		UserID: userID, TokenHash: hash, LastSeenAt: lastSeen, ExpiresAt: expires,
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	return s
}
