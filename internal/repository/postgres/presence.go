package postgres

import (
	"context"
	"fmt"
	"time"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"github.com/arrowwhi/messenger-stream/internal/domain/presence"
)

// PresenceRepo — круг видимости присутствия и users.last_seen_at. Реализует
// presence.Contacts и presence.LastSeenStore.
type PresenceRepo struct {
	pool *Pool
}

var (
	_ presence.Contacts      = (*PresenceRepo)(nil)
	_ presence.LastSeenStore = (*PresenceRepo)(nil)
)

// NewPresenceRepo создаёт репозиторий присутствия.
func NewPresenceRepo(pool *Pool) *PresenceRepo {
	return &PresenceRepo{pool: pool}
}

// Contacts — соседи пользователя по чатам с их last_seen_at. Общий чат —
// любая группа или личный чат, в котором есть сообщения: пустой личный чат
// статус не раскрывает. Индекс chat_members_user_id_idx даёт чаты
// пользователя, первичный ключ (chat_id, user_id) — их участников.
func (r *PresenceRepo) Contacts(ctx context.Context, userID int64) ([]presence.Contact, error) {
	rows, err := r.pool.Query(infrapg.WithQueryName(ctx, "presence.contacts"),
		`SELECT DISTINCT u.id, u.last_seen_at
		   FROM chat_members cm1
		   JOIN chats c ON c.id = cm1.chat_id
		   JOIN chat_members cm2 ON cm2.chat_id = cm1.chat_id AND cm2.user_id <> cm1.user_id
		   JOIN users u ON u.id = cm2.user_id
		  WHERE cm1.user_id = $1
		    AND (c.type = 'group' OR c.last_message_id IS NOT NULL)`,
		userID)
	if err != nil {
		return nil, fmt.Errorf("presence contacts: %w", err)
	}
	defer rows.Close()
	var out []presence.Contact
	for rows.Next() {
		var (
			c    presence.Contact
			seen *time.Time
		)
		if err := rows.Scan(&c.UserID, &seen); err != nil {
			return nil, fmt.Errorf("presence contacts: %w", err)
		}
		if seen != nil {
			c.LastSeenAt = *seen
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("presence contacts: %w", err)
	}
	return out, nil
}

// SetLastSeen записывает last_seen_at одним запросом; более позднее уже
// записанное значение остаётся (GREATEST пропускает NULL).
func (r *PresenceRepo) SetLastSeen(ctx context.Context, userIDs []int64, at time.Time) error {
	if len(userIDs) == 0 {
		return nil
	}
	_, err := r.pool.Exec(infrapg.WithQueryName(ctx, "presence.set_last_seen"),
		`UPDATE users SET last_seen_at = GREATEST(last_seen_at, $2) WHERE id = ANY($1)`,
		userIDs, at)
	if err != nil {
		return fmt.Errorf("set last seen: %w", err)
	}
	return nil
}
