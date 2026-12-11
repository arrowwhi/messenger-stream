//go:build integration

package postgres_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
)

// chatExplainSeed — объём данных для планов: ~200 пользователей, 100 чатов
// (60 личных и 40 групп; пользователь 1 состоит во всех), ~100 тыс. сообщений,
// из них ~30 % в одном чате (группа id 1), реакции на ~10 % сообщений и
// указатели прочтения.
const chatExplainSeed = `
INSERT INTO users (login, name, password_hash)
SELECT 'user_' || i, 'Пользователь ' || i, 'h' FROM generate_series(1, 200) AS i;

INSERT INTO chats (type, title, owner_id)
SELECT 'group', 'Группа ' || i, 1 FROM generate_series(1, 40) AS i;
INSERT INTO chats (type, owner_id, direct_user_lo, direct_user_hi)
SELECT 'direct', 1, 1, i FROM generate_series(2, 61) AS i;

INSERT INTO chat_members (chat_id, user_id)
SELECT id, 1 FROM chats;
INSERT INTO chat_members (chat_id, user_id)
SELECT id, direct_user_hi FROM chats WHERE type = 'direct';
INSERT INTO chat_members (chat_id, user_id)
SELECT DISTINCT c.id, 2 + (c.id * 7 + k * 13) % 198
FROM chats c, generate_series(1, 10) AS k
WHERE c.type = 'group'
ON CONFLICT DO NOTHING;

-- 30 тыс. сообщений в группе 1, 70 тыс. — по остальным чатам вперемешку.
INSERT INTO messages (chat_id, author_id, kind, text, created_at)
SELECT CASE WHEN i % 10 < 3 THEN 1 ELSE 2 + (i * 31) % 99 END,
       CASE WHEN i % 4 = 0 THEN 1 ELSE 2 + i % 198 END,
       'text', 'сообщение ' || i,
       now() - (100000 - i) * interval '1 second'
FROM generate_series(1, 100000) AS i;
-- Каждое двадцатое сообщение — ответ на предыдущее сообщение того же чата.
UPDATE messages m SET reply_to_id = (
  SELECT max(p.id) FROM messages p WHERE p.chat_id = m.chat_id AND p.id < m.id)
WHERE m.id % 20 = 0;

INSERT INTO reactions (message_id, user_id, emoji)
SELECT m.id, 2 + (m.id + k) % 198,
       (ARRAY[U&'\+01F44D', U&'\2764\FE0F', U&'\+01F602', U&'\+01F62E', U&'\+01F622', U&'\+01F525'])[1 + (m.id + k) % 6]
FROM messages m, generate_series(1, 3) AS k
WHERE m.id % 10 = 0
ON CONFLICT DO NOTHING;

UPDATE chats c SET last_message_id = s.last
FROM (SELECT chat_id, max(id) AS last FROM messages GROUP BY chat_id) s
WHERE s.chat_id = c.id;

-- Пользователь 1 не прочитал сообщения из последних 2000 id каждого чата;
-- остальные — до середины.
UPDATE chat_members cm SET last_read_message_id = GREATEST(0, c.last_message_id - 2000)
FROM chats c WHERE c.id = cm.chat_id AND cm.user_id = 1;
UPDATE chat_members cm SET last_read_message_id = c.last_message_id / 2
FROM chats c WHERE c.id = cm.chat_id AND cm.user_id <> 1;
`

// TestChatExplain печатает планы итоговых запросов списка чатов и истории на
// объёме, близком к боевому. Запуск: CHAT_EXPLAIN=1 go test -tags=integration
// -run TestChatExplain -v ./internal/repository/postgres/. Тексты запросов —
// из репозитория (chat_export_test.go).
func TestChatExplain(t *testing.T) {
	if os.Getenv("CHAT_EXPLAIN") == "" {
		t.Skip("set CHAT_EXPLAIN=1 to print query plans")
	}
	db := newChatDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	start := time.Now()
	if _, err := db.pool.Raw().Exec(ctx, chatExplainSeed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// VACUUM — как после автовакуума: без него в индексах остаются мёртвые
	// версии строк от UPDATE сида. В транзакции (многооператорный запрос) не работает.
	if _, err := db.pool.Raw().Exec(ctx, "VACUUM ANALYZE"); err != nil {
		t.Fatalf("vacuum: %v", err)
	}
	t.Logf("seeded in %s: %d messages, %d reactions", time.Since(start).Round(time.Millisecond),
		chatCount(t, db, `SELECT count(*) FROM messages`), chatCount(t, db, `SELECT count(*) FROM reactions`))

	// Большой чат — 30 % сообщений, малый — около 0,7 %.
	const me, bigChat, smallChat = int64(1), int64(1), int64(50)
	var middle int64
	if err := db.pool.Raw().QueryRow(ctx,
		`SELECT id FROM messages WHERE chat_id = $1 ORDER BY id OFFSET 15000 LIMIT 1`, bigChat).Scan(&middle); err != nil {
		t.Fatal(err)
	}

	explain := func(name, sql string, args ...any) {
		t.Helper()
		rows, err := db.pool.Raw().Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+sql, args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer rows.Close()
		var plan []string
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			plan = append(plan, line)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Logf("\n=== %s ===\n%s", name, strings.Join(plan, "\n"))
	}
	history := func(name string, chatID int64, q chat.HistoryQuery) {
		t.Helper()
		sql, args, err := postgres.ChatHistorySQL(chatID, q)
		if err != nil {
			t.Fatal(err)
		}
		explain(name, sql, args...)
	}

	sql, args := postgres.ChatListViewsSQL(me, nil, 50)
	explain("list chats: first page of 50", sql, args...)
	// Курсор после 25-го чата списка — вторая страница.
	var cursorLast int64
	if err := db.pool.Raw().QueryRow(ctx,
		`SELECT last_message_id FROM chats ORDER BY last_message_id DESC NULLS FIRST OFFSET 24 LIMIT 1`).Scan(&cursorLast); err != nil {
		t.Fatal(err)
	}
	sql, args = postgres.ChatListViewsSQL(me, &chat.ListCursor{LastMessageID: cursorLast}, 25)
	explain("list chats: second page of 25 after cursor", sql, args...)
	sql, args = postgres.ChatGetViewSQL(bigChat, me)
	explain("get chat view: big chat", sql, args...)

	zero := int64(0)
	history("history big: latest 50", bigChat, chat.HistoryQuery{Limit: 50})
	history("history big: before middle", bigChat, chat.HistoryQuery{Before: &middle, Limit: 50})
	history("history big: after middle", bigChat, chat.HistoryQuery{After: &middle, Limit: 50})
	history("history big: around middle", bigChat, chat.HistoryQuery{Around: &middle, Limit: 50})
	explain("history big: has_more_before for after middle", postgres.ChatHasBeforeSQL, bigChat, middle)
	explain("history big: has_more_before for after 0 (nothing before)", postgres.ChatHasBeforeSQL, bigChat, zero)
	history("history small: latest 50", smallChat, chat.HistoryQuery{Limit: 50})
	history("history small: before middle", smallChat, chat.HistoryQuery{Before: &middle, Limit: 50})
	history("history small: after middle", smallChat, chat.HistoryQuery{After: &middle, Limit: 50})
	history("history small: around middle", smallChat, chat.HistoryQuery{Around: &middle, Limit: 50})
	explain("history small: has_more_before for after 0 (nothing before)", postgres.ChatHasBeforeSQL, smallChat, zero)

	var pageIDs []int64
	rows, err := db.pool.Raw().Query(ctx,
		`SELECT id FROM messages WHERE chat_id = $1 AND id > $2 ORDER BY id LIMIT 50`, bigChat, middle)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		pageIDs = append(pageIDs, id)
	}
	rows.Close()
	sql, args, err = postgres.ChatReactionsSQL(pageIDs)
	if err != nil {
		t.Fatal(err)
	}
	explain("reactions: batch for a page of 50", sql, args...)

	// Худший случай списка: пользователь не прочитал ничего — непрочитанные
	// считаются по всей истории каждого чата, включая 30 тыс. в большом.
	if _, err := db.pool.Raw().Exec(ctx, `UPDATE chat_members SET last_read_message_id = 0 WHERE user_id = $1`, me); err != nil {
		t.Fatal(err)
	}
	if _, err := db.pool.Raw().Exec(ctx, `ANALYZE chat_members`); err != nil {
		t.Fatal(err)
	}
	sql, args = postgres.ChatListViewsSQL(me, nil, 50)
	explain("list chats: nothing read, first page of 50", sql, args...)
	sql, args = postgres.ChatGetViewSQL(bigChat, me)
	explain("get chat view: big chat, nothing read", sql, args...)
}
