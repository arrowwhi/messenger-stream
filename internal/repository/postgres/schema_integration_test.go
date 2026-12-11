//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/arrowwhi/infrastructure/connections/postgres/migrate"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	"github.com/arrowwhi/messenger-stream/migrations"
)

// schemaTables — таблицы миграции 00002_schema.sql.
var schemaTables = []string{"users", "sessions", "invites", "chats", "chat_members", "messages", "reactions"}

func tableCount(ctx context.Context, t *testing.T, pool *postgres.Pool) int {
	t.Helper()
	var n int
	err := pool.Raw().QueryRow(ctx,
		`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = ANY($1)`,
		schemaTables).Scan(&n)
	if err != nil {
		t.Fatalf("count tables: %v", err)
	}
	return n
}

// Каждая миграция откатывается: up → down до 00001 → up на чистой базе.
func TestMigrate_UpDownUp(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool, err := postgres.NewPool(ctx, config.Postgres{DSN: startPostgres(t), MaxConns: 2, MinConns: 0})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	defer pool.Close()

	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("up: %v", err)
	}
	latest, err := postgres.SchemaVersion(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if latest < 2 {
		t.Fatalf("schema version after up = %d, want >= 2", latest)
	}
	if n := tableCount(ctx, t, pool); n != len(schemaTables) {
		t.Fatalf("after up: %d of %d tables", n, len(schemaTables))
	}

	// Откатываем по одной до базовой 00001.
	for v := latest; v > 1; v-- {
		if err := migrate.Down(ctx, pool, migrations.FS, "."); err != nil {
			t.Fatalf("down from %d: %v", v, err)
		}
	}
	if v, err := postgres.SchemaVersion(ctx, pool); err != nil || v != 1 {
		t.Fatalf("version after down = %d, %v; want 1", v, err)
	}
	if n := tableCount(ctx, t, pool); n != 0 {
		t.Fatalf("after down: %d tables left", n)
	}

	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("second up: %v", err)
	}
	if v, err := postgres.SchemaVersion(ctx, pool); err != nil || v != latest {
		t.Fatalf("version after second up = %d, %v; want %d", v, err, latest)
	}
	if n := tableCount(ctx, t, pool); n != len(schemaTables) {
		t.Fatalf("after second up: %d of %d tables", n, len(schemaTables))
	}
}

// Ограничения схемы ловят несогласованные данные.
func TestSchema_Constraints(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool, err := postgres.NewPool(ctx, config.Postgres{DSN: startPostgres(t), MaxConns: 2, MinConns: 0})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatalf("up: %v", err)
	}

	db := pool.Raw()
	exec := func(sql string, args ...any) error {
		_, err := db.Exec(ctx, sql, args...)
		return err
	}
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := exec(sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	mustFail := func(constraint, sql string, args ...any) {
		t.Helper()
		err := exec(sql, args...)
		var pgErr *pgconn.PgError
		if err == nil {
			t.Errorf("%s: statement succeeded, want violation of %s", sql, constraint)
			return
		}
		if !errors.As(err, &pgErr) || pgErr.ConstraintName != constraint {
			t.Errorf("%s: error %v, want violation of %s", sql, err, constraint)
		}
	}

	mustExec(`INSERT INTO users (login, name, password_hash) VALUES ('anna', 'Анна', 'h'), ('oleg', 'Олег', 'h'), ('masha', 'Маша', 'h')`)
	mustFail("users_login_check", `INSERT INTO users (login, name, password_hash) VALUES ('Anna', 'Анна', 'h')`)
	mustFail("users_login_key", `INSERT INTO users (login, name, password_hash) VALUES ('anna', 'Другая', 'h')`)
	mustFail("users_name_check", `INSERT INTO users (login, name, password_hash) VALUES ('empty', '', 'h')`)

	mustFail("sessions_token_hash_check", `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES (1, '\x00', now())`)

	mustExec(`INSERT INTO invites (code, created_by) VALUES ('aW52aXRlQ29kZTAwMDAx', 1)`)
	mustFail("invites_code_check", `INSERT INTO invites (code, created_by) VALUES ('short', 1)`)
	mustFail("invites_used_check", `UPDATE invites SET used_by = 2 WHERE id = 1`)
	mustExec(`UPDATE invites SET used_by = 2, used_at = now() WHERE id = 1`)
	mustFail("invites_used_or_revoked_check", `UPDATE invites SET revoked_at = now() WHERE id = 1`)

	// Личный чат: пара упорядочена, уникальна, без названия; группа — с названием.
	mustExec(`INSERT INTO chats (type, owner_id, direct_user_lo, direct_user_hi) VALUES ('direct', 1, 1, 2)`)
	mustFail("chats_direct_pair_key", `INSERT INTO chats (type, owner_id, direct_user_lo, direct_user_hi) VALUES ('direct', 2, 1, 2)`)
	mustFail("chats_direct_pair_check", `INSERT INTO chats (type, owner_id, direct_user_lo, direct_user_hi) VALUES ('direct', 2, 2, 1)`)
	mustFail("chats_direct_pair_check", `INSERT INTO chats (type, owner_id, direct_user_lo, direct_user_hi) VALUES ('direct', 2, 1, 3)`)
	mustFail("chats_title_check", `INSERT INTO chats (type, owner_id) VALUES ('group', 1)`)
	mustFail("chats_title_check", `INSERT INTO chats (type, title, owner_id, direct_user_lo, direct_user_hi) VALUES ('direct', 'x', 1, 1, 3)`)

	// Неудачные вставки расходуют значения identity, поэтому id берём из RETURNING.
	returning := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	group := returning(`INSERT INTO chats (type, title, owner_id) VALUES ('group', 'Поход на выходных', 1) RETURNING id`)
	mustExec(`INSERT INTO chat_members (chat_id, user_id) VALUES ($1, 1), ($1, 2)`, group)

	// Сообщения: текст против системного, идемпотентность client_id.
	const clientID = "3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11"
	text := returning(`INSERT INTO messages (chat_id, author_id, kind, text, client_id) VALUES ($1, 1, 'text', 'Привет', $2) RETURNING id`, group, clientID)
	mustFail("messages_author_client_id_key",
		`INSERT INTO messages (chat_id, author_id, kind, text, client_id) VALUES ($1, 1, 'text', 'Ещё', $2)`, group, clientID)
	mustFail("messages_text_kind_check", `INSERT INTO messages (chat_id, author_id, kind, text) VALUES ($1, 1, 'text', '')`, group)
	mustFail("messages_text_kind_check", `INSERT INTO messages (chat_id, author_id, kind, text, system_event) VALUES ($1, 1, 'system', 'x', 'member_left')`, group)
	mustFail("messages_system_event_check", `INSERT INTO messages (chat_id, author_id, kind, system_event) VALUES ($1, 1, 'system', 'message_deleted')`, group)
	system := returning(`INSERT INTO messages (chat_id, author_id, kind, system_event, system_payload) VALUES ($1, 1, 'system', 'members_added', '{"user_ids":[2]}') RETURNING id`, group)
	mustExec(`UPDATE chats SET last_message_id = $1 WHERE id = $2`, system, group)

	// Реакции: только из набора (❤️ — с U+FE0F), одна на пользователя.
	for _, e := range []string{"👍", "❤️", "😂", "😮", "😢", "🔥"} {
		mustExec(`INSERT INTO reactions (message_id, user_id, emoji) VALUES ($1, 2, $2)
			ON CONFLICT (message_id, user_id) DO UPDATE SET emoji = EXCLUDED.emoji`, text, e)
	}
	mustFail("reactions_emoji_check", `INSERT INTO reactions (message_id, user_id, emoji) VALUES ($1, 1, $2)`, text, "❤")
	mustFail("reactions_pkey", `INSERT INTO reactions (message_id, user_id, emoji) VALUES ($1, 2, '👍')`, text)

	// Удаление чата уносит участников, сообщения и реакции.
	mustExec(`DELETE FROM chats WHERE id = $1`, group)
	var left int
	if err := db.QueryRow(ctx, `SELECT (SELECT count(*) FROM messages) + (SELECT count(*) FROM reactions) + (SELECT count(*) FROM chat_members)`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d rows left after deleting the chat", left)
	}
}
