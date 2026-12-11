package postgres

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

// Перевод ошибок pgx в ошибки переписки живёт здесь, а общий errors.go не
// правится, пока параллельно идут задачи аккаунтов.

// chatConstraintErrors — какие нарушения ограничений схемы (имена из
// migrations/00002_schema.sql) означают доменную ошибку переписки.
var chatConstraintErrors = map[string]error{
	"chats_owner_id_fkey":           chat.ErrUserNotFound,
	"chats_direct_user_lo_fkey":     chat.ErrUserNotFound,
	"chats_direct_user_hi_fkey":     chat.ErrUserNotFound,
	"chat_members_user_id_fkey":     chat.ErrUserNotFound,
	"chat_members_chat_id_fkey":     chat.ErrChatNotFound,
	"messages_author_id_fkey":       chat.ErrUserNotFound,
	"messages_chat_id_fkey":         chat.ErrChatNotFound,
	"messages_reply_to_id_fkey":     chat.ErrReplyNotFound,
	"messages_author_client_id_key": chat.ErrIdempotencyConflict,
	"reactions_message_id_fkey":     chat.ErrMessageNotFound,
	"reactions_user_id_fkey":        chat.ErrUserNotFound,
}

// mapChatError переводит ошибку pgx в доменную ошибку переписки: «нет строк» —
// в noRows (если задана), нарушение внешнего ключа или уникальности — по
// имени ограничения. Остальное оборачивается с именем операции op и уходит
// наверх как внутренняя ошибка.
func mapChatError(op string, err error, noRows error) error {
	if err == nil {
		return nil
	}
	if noRows != nil && infrapg.IsNoRows(err) {
		return noRows
	}
	if infrapg.IsForeignKeyViolation(err) || infrapg.IsUniqueViolation(err) {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			if domainErr, ok := chatConstraintErrors[pgErr.ConstraintName]; ok {
				return domainErr
			}
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}
