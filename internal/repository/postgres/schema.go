package postgres

import (
	"context"
	"fmt"
)

// HasSchema сообщает, применены ли миграции схемы (есть таблица users).
// Только читает каталог: в отличие от goose, не создаёт служебных таблиц —
// нужна командам администратора, которые миграции не запускают.
func HasSchema(ctx context.Context, pool *Pool) (bool, error) {
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.users') IS NOT NULL`).Scan(&ok); err != nil {
		return false, fmt.Errorf("check schema: %w", err)
	}
	return ok, nil
}
