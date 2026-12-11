package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// Ограничения схемы (migrations/00002_schema.sql), которые означают
// бизнес-ситуацию, а не аварию.
const constraintUsersLoginKey = "users_login_key"

// mapUserError переводит ошибки pgx в доменные ошибки пакета user: нет строк →
// user.ErrNotFound, занятый логин → user.ErrLoginTaken. Остальное уходит наверх
// как есть и становится 500 на транспорте. Общий mapError (errors.go) не
// трогаем: правила чатов добавит их репозиторий.
func mapUserError(err error) error {
	switch {
	case err == nil:
		return nil
	case infrapg.IsNoRows(err):
		return user.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if infrapg.IsUniqueViolation(err) && errors.As(err, &pgErr) && pgErr.ConstraintName == constraintUsersLoginKey {
		return user.ErrLoginTaken
	}
	return err
}
