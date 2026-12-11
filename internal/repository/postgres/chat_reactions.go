package postgres

import (
	"context"

	sq "github.com/Masterminds/squirrel"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

// ChatReactionRepo — реакции (chat.ReactionStore). Одна реакция пользователя
// на сообщение (PK (message_id, user_id)): новая заменяет прежнюю.
type ChatReactionRepo struct {
	pool *Pool
}

// NewChatReactionRepo создаёт репозиторий реакций.
func NewChatReactionRepo(pool *Pool) *ChatReactionRepo {
	return &ChatReactionRepo{pool: pool}
}

// Set ставит или заменяет реакцию. Замена обновляет created_at — реакция
// встаёт в конец порядка; та же реакция повторно ничего не меняет.
func (r *ChatReactionRepo) Set(ctx context.Context, messageID, userID int64, e chat.Emoji) (bool, error) {
	n, err := chatExec(ctx, r.pool, "chat.reaction_set", infrapg.Builder().
		Insert("reactions").
		Columns("message_id", chatColUserID, "emoji").
		Values(messageID, userID, string(e)).
		Suffix(`ON CONFLICT (message_id, user_id) DO UPDATE
			SET emoji = EXCLUDED.emoji, created_at = now()
			WHERE reactions.emoji <> EXCLUDED.emoji`))
	if err != nil {
		return false, mapChatError("set reaction", err, nil)
	}
	return n > 0, nil
}

// Remove снимает реакцию пользователя; идемпотентно.
func (r *ChatReactionRepo) Remove(ctx context.Context, messageID, userID int64) (bool, error) {
	n, err := chatExec(ctx, r.pool, "chat.reaction_remove", infrapg.Builder().
		Delete("reactions").
		Where(sq.Eq{"message_id": messageID, chatColUserID: userID}))
	if err != nil {
		return false, mapChatError("remove reaction", err, nil)
	}
	return n > 0, nil
}

// ListByMessage возвращает реакции сообщения по видам.
func (r *ChatReactionRepo) ListByMessage(ctx context.Context, messageID int64) ([]chat.ReactionGroup, error) {
	byMessage, err := chatLoadReactions(ctx, r.pool, []int64{messageID})
	if err != nil {
		return nil, err
	}
	if groups, ok := byMessage[messageID]; ok {
		return groups, nil
	}
	return []chat.ReactionGroup{}, nil
}
