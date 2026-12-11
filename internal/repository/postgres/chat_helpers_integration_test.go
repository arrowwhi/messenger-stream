//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
)

// chatDB — база с применёнными миграциями и репозиториями переписки.
//
// Контейнер — один на тест верхнего уровня: startPostgres привязывает его к
// t.Cleanup конкретного теста, поэтому общий на пакет без TestMain не сделать.
// Подтесты делят контейнер и перед началом очищают таблицы (reset).
type chatDB struct {
	pool      *postgres.Pool
	chats     *postgres.ChatRepo
	members   *postgres.ChatMemberRepo
	messages  *postgres.ChatMessageRepo
	reactions *postgres.ChatReactionRepo
	tx        *postgres.Transactor
}

func newChatDB(t *testing.T) *chatDB {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	dsn := startPostgres(t)
	// Проброс порта Docker Desktop иногда ещё не готов в момент, когда сервер
	// в контейнере уже пишет о готовности: первое подключение получает EOF.
	var (
		pool *postgres.Pool
		err  error
	)
	for attempt := range 10 {
		pool, err = postgres.NewPool(ctx, config.Postgres{DSN: dsn, MaxConns: 16, MinConns: 0})
		if err == nil {
			break
		}
		t.Logf("NewPool attempt %d: %v", attempt+1, err)
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return &chatDB{
		pool:      pool,
		chats:     postgres.NewChatRepo(pool),
		members:   postgres.NewChatMemberRepo(pool),
		messages:  postgres.NewChatMessageRepo(pool),
		reactions: postgres.NewChatReactionRepo(pool),
		tx:        postgres.NewTransactor(pool),
	}
}

// reset очищает таблицы и счётчики id: подтесты начинают с пустой базы.
func (db *chatDB) reset(t *testing.T) {
	t.Helper()
	_, err := db.pool.Raw().Exec(context.Background(),
		`TRUNCATE users, sessions, invites, chats, chat_members, messages, reactions RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}
}

// chatCtx — контекст теста с таймаутом.
func chatCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// chatFixtureUsers создаёт пользователей с данными именами прямыми INSERT и
// возвращает их id в том же порядке.
func chatFixtureUsers(t *testing.T, db *chatDB, names ...string) []int64 {
	t.Helper()
	ids := make([]int64, 0, len(names))
	for _, name := range names {
		var id int64
		err := db.pool.Raw().QueryRow(context.Background(),
			`INSERT INTO users (login, name, email, password_hash)
			VALUES ('u_' || substr(md5(random()::text), 1, 12), $1, $1 || '@example.test', 'secret-hash')
			RETURNING id`, name).Scan(&id)
		if err != nil {
			t.Fatalf("insert user %q: %v", name, err)
		}
		ids = append(ids, id)
	}
	return ids
}

// chatFixtureNUsers создаёт n пользователей с именами user1…userN.
func chatFixtureNUsers(t *testing.T, db *chatDB, n int) []int64 {
	t.Helper()
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("user%d", i+1)
	}
	return chatFixtureUsers(t, db, names...)
}

// chatFixtureGroup создаёт группу владельца owner с участниками.
func chatFixtureGroup(t *testing.T, db *chatDB, owner int64, members ...int64) chat.Chat {
	t.Helper()
	c, err := db.chats.CreateGroup(chatCtx(t), owner, "Группа", members)
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	return c
}

// chatFixtureDirect открывает личный чат.
func chatFixtureDirect(t *testing.T, db *chatDB, creator, peer int64) chat.Chat {
	t.Helper()
	c, _, err := db.chats.OpenDirect(chatCtx(t), creator, peer)
	if err != nil {
		t.Fatalf("OpenDirect: %v", err)
	}
	return c
}

// chatFixtureText отправляет текстовое сообщение без client_id.
func chatFixtureText(t *testing.T, db *chatDB, chatID, author int64) chat.Message {
	t.Helper()
	m, _, err := db.messages.InsertText(chatCtx(t), chat.NewText{ChatID: chatID, AuthorID: author, Text: "текст"})
	if err != nil {
		t.Fatalf("InsertText: %v", err)
	}
	return m
}

// chatFixtureClientID — детерминированный client_id из числа.
func chatFixtureClientID(n byte) chat.ClientID {
	return chat.ClientID{0x3f, 0x0c, 0x1a, 0x52, 0x6a, 0x1e, 0x4c, 0x47, 0x9a, 0x3e, 0x5b, 0x1d, 0x1f, 0x0b, 0x9a, n}
}

// chatWantErr проверяет, что err — want (через errors.Is).
func chatWantErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: err = %v, want %v", what, err, want)
	}
}

// chatMust падает на неожиданной ошибке.
func chatMust(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

// chatCount выполняет SELECT count(*) … и возвращает число.
func chatCount(t *testing.T, db *chatDB, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.pool.Raw().QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// chatMessageIDs — id сообщений страницы.
func chatMessageIDs(msgs []chat.Message) []int64 {
	ids := make([]int64, 0, len(msgs))
	for _, m := range msgs {
		ids = append(ids, m.ID)
	}
	return ids
}
