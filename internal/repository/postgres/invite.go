package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// InviteRepo — инвайты в таблице invites. Реализует user.InviteRepository.
//
// Активный инвайт — used_at IS NULL AND revoked_at IS NULL.
type InviteRepo struct {
	pool *Pool
}

var _ user.InviteRepository = (*InviteRepo)(nil)

// NewInviteRepo создаёт репозиторий инвайтов.
func NewInviteRepo(pool *Pool) *InviteRepo {
	return &InviteRepo{pool: pool}
}

const inviteColumns = "id, code, created_by, created_at, used_by, used_at, revoked_at"

// scanInvite читает строку с колонками inviteColumns (и, если dest не пуст,
// дополнительными колонками после них).
func scanInvite(row pgx.Row, extra ...any) (user.Invite, error) {
	var (
		i      user.Invite
		usedBy *int64
	)
	dest := append([]any{&i.ID, &i.Code, &i.CreatedBy, &i.CreatedAt, &usedBy, &i.UsedAt, &i.RevokedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return user.Invite{}, err
	}
	if usedBy != nil {
		i.UsedBy = *usedBy
	}
	return i, nil
}

// Create вставляет инвайт под блокировкой строки автора в users: параллельные
// Create одного автора выполняются по очереди, и подсчёт активных инвайтов не
// устаревает между проверкой и вставкой. Блокировка — FOR NO KEY UPDATE: она
// не конфликтует с FOR KEY SHARE, который берут проверки внешних ключей при
// вставке сессий и инвайтов этого пользователя. Если ctx уже в транзакции, работа
// идёт в SAVEPOINT внутри неё.
func (r *InviteRepo) Create(ctx context.Context, createdBy int64, code string) (user.Invite, error) {
	var created user.Invite
	err := r.pool.InTx(ctx, func(ctx context.Context) error {
		var locked int64
		if err := r.pool.QueryRow(ctx,
			`SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, createdBy).Scan(&locked); err != nil {
			return mapUserError(err)
		}

		var active int
		if err := r.pool.QueryRow(ctx,
			`SELECT count(*) FROM invites
			 WHERE created_by = $1 AND used_at IS NULL AND revoked_at IS NULL`, createdBy).Scan(&active); err != nil {
			return err
		}
		if active >= user.MaxActiveInvites {
			return user.ErrInviteLimit
		}

		inv, err := scanInvite(r.pool.QueryRow(ctx,
			`INSERT INTO invites (code, created_by) VALUES ($1, $2) RETURNING `+inviteColumns,
			code, createdBy))
		if err != nil {
			return err
		}
		created = inv
		return nil
	})
	if err != nil {
		return user.Invite{}, fmt.Errorf("create invite: %w", mapUserError(err))
	}
	return created, nil
}

func (r *InviteRepo) ByCode(ctx context.Context, code string) (user.Invite, error) {
	inv, err := scanInvite(r.pool.QueryRow(ctx, `SELECT `+inviteColumns+` FROM invites WHERE code = $1`, code))
	if err != nil {
		return user.Invite{}, fmt.Errorf("invite by code: %w", mapUserError(err))
	}
	return inv, nil
}

func (r *InviteRepo) ListByCreator(ctx context.Context, createdBy, beforeID int64, limit int) ([]user.InviteWithUser, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT i.id, i.code, i.created_by, i.created_at, i.used_by, i.used_at, i.revoked_at,
		        u.login, u.name, u.email, u.created_at
		 FROM invites i
		 LEFT JOIN users u ON u.id = i.used_by
		 WHERE i.created_by = $1 AND i.revoked_at IS NULL AND ($2::bigint = 0 OR i.id < $2::bigint)
		 ORDER BY i.id DESC
		 LIMIT $3`,
		createdBy, beforeID, limit)
	if err != nil {
		return nil, fmt.Errorf("list invites: %w", mapUserError(err))
	}
	defer rows.Close()

	out := []user.InviteWithUser{}
	for rows.Next() {
		var (
			login, name, email *string
			userCreatedAt      *time.Time
		)
		inv, err := scanInvite(rows, &login, &name, &email, &userCreatedAt)
		if err != nil {
			return nil, fmt.Errorf("list invites: scan: %w", err)
		}
		item := user.InviteWithUser{Invite: inv}
		if inv.UsedBy != 0 && login != nil && name != nil && userCreatedAt != nil {
			// Хеш пароля сюда не читаем: профиль нужен только для показа.
			u := user.User{ID: inv.UsedBy, Login: *login, Name: *name, CreatedAt: *userCreatedAt}
			if email != nil {
				u.Email = *email
			}
			item.UsedBy = &u
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list invites: %w", mapUserError(err))
	}
	return out, nil
}

func (r *InviteRepo) Revoke(ctx context.Context, id, createdBy int64, at time.Time) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE invites SET revoked_at = $3
		 WHERE id = $1 AND created_by = $2 AND used_at IS NULL AND revoked_at IS NULL`,
		id, createdBy, at)
	if err != nil {
		return fmt.Errorf("revoke invite: %w", mapUserError(err))
	}
	if tag.RowsAffected() == 1 {
		return nil
	}

	// Ничего не обновили — выясняем почему: нет/чужой/отозван → 404, использован → 409.
	var used, revoked bool
	err = r.pool.QueryRow(ctx,
		`SELECT used_at IS NOT NULL, revoked_at IS NOT NULL FROM invites WHERE id = $1 AND created_by = $2`,
		id, createdBy).Scan(&used, &revoked)
	switch {
	case err != nil:
		return fmt.Errorf("revoke invite: %w", mapUserError(err))
	case used:
		return fmt.Errorf("revoke invite: %w", user.ErrInviteUsed)
	default:
		return fmt.Errorf("revoke invite: %w", user.ErrNotFound)
	}
}

func (r *InviteRepo) LockActiveByCode(ctx context.Context, code string) (user.Invite, error) {
	inv, err := scanInvite(r.pool.QueryRow(ctx,
		`SELECT `+inviteColumns+` FROM invites
		 WHERE code = $1 AND used_at IS NULL AND revoked_at IS NULL
		 FOR UPDATE`, code))
	if err != nil {
		err = mapUserError(err)
		if errors.Is(err, user.ErrNotFound) {
			err = user.ErrInviteInvalid
		}
		return user.Invite{}, fmt.Errorf("lock invite: %w", err)
	}
	return inv, nil
}

func (r *InviteRepo) MarkUsed(ctx context.Context, id, userID int64, at time.Time) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE invites SET used_by = $2, used_at = $3
		 WHERE id = $1 AND used_at IS NULL AND revoked_at IS NULL`,
		id, userID, at)
	if err != nil {
		return fmt.Errorf("mark invite used: %w", mapUserError(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("mark invite used: %w", user.ErrInviteInvalid)
	}
	return nil
}
