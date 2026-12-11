package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// UserRepo — пользователи в таблице users. Реализует user.UserRepository.
// Запросы идут через пул: если в ctx есть транзакция (Transactor), они
// выполняются в ней.
type UserRepo struct {
	pool *Pool
}

var _ user.UserRepository = (*UserRepo)(nil)

// NewUserRepo создаёт репозиторий пользователей.
func NewUserRepo(pool *Pool) *UserRepo {
	return &UserRepo{pool: pool}
}

const userColumns = "id, login, name, email, password_hash, created_at"

// scanUser читает строку с колонками userColumns (email может быть NULL).
func scanUser(row pgx.Row) (user.User, error) {
	var (
		u     user.User
		email *string
	)
	if err := row.Scan(&u.ID, &u.Login, &u.Name, &email, &u.PasswordHash, &u.CreatedAt); err != nil {
		return user.User{}, err
	}
	if email != nil {
		u.Email = *email
	}
	return u, nil
}

// nullIfEmpty — пустая строка становится NULL.
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (r *UserRepo) Create(ctx context.Context, u user.User) (user.User, error) {
	row := r.pool.QueryRow(ctx,
		`INSERT INTO users (login, name, email, password_hash)
		 VALUES ($1, $2, $3, $4)
		 RETURNING `+userColumns,
		u.Login, u.Name, nullIfEmpty(u.Email), u.PasswordHash)
	created, err := scanUser(row)
	if err != nil {
		return user.User{}, fmt.Errorf("create user: %w", mapUserError(err))
	}
	return created, nil
}

func (r *UserRepo) ByID(ctx context.Context, id int64) (user.User, error) {
	u, err := scanUser(r.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id))
	if err != nil {
		return user.User{}, fmt.Errorf("user by id: %w", mapUserError(err))
	}
	return u, nil
}

func (r *UserRepo) ByLogin(ctx context.Context, login string) (user.User, error) {
	u, err := scanUser(r.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE login = $1`, login))
	if err != nil {
		return user.User{}, fmt.Errorf("user by login: %w", mapUserError(err))
	}
	return u, nil
}

func (r *UserRepo) ByIDs(ctx context.Context, ids []int64) ([]user.User, error) {
	if len(ids) == 0 {
		return []user.User{}, nil
	}
	// Порядок ids сохраняется через WITH ORDINALITY; повторы id дают повторы строк.
	rows, err := r.pool.Query(ctx,
		`SELECT u.id, u.login, u.name, u.email, u.password_hash, u.created_at
		 FROM unnest($1::bigint[]) WITH ORDINALITY AS q(id, pos)
		 JOIN users u ON u.id = q.id
		 ORDER BY q.pos`, ids)
	if err != nil {
		return nil, fmt.Errorf("users by ids: %w", mapUserError(err))
	}
	return collectUsers(rows, "users by ids")
}

func (r *UserRepo) Search(ctx context.Context, s user.UserSearch) ([]user.User, error) {
	// Ключ сортировки — (lower(name), id); курсор — строго после ключа. lower()
	// от имени из курсора считает база: так ключ совпадает с сортировкой при
	// любой локали.
	// Поиск подстроки — strpos по lower(): без экранирования % и _ в запросе.
	var (
		afterName *string
		afterID   int64
	)
	if s.After != nil {
		afterName, afterID = &s.After.Name, s.After.ID
	}
	rows, err := r.pool.Query(ctx,
		`SELECT `+userColumns+`
		 FROM users
		 WHERE id <> $1
		   AND ($2 = '' OR strpos(lower(name), lower($2)) > 0 OR strpos(login, lower($2)) > 0)
		   AND ($3::text IS NULL OR (lower(name), id) > (lower($3::text), $4::bigint))
		 ORDER BY lower(name), id
		 LIMIT $5`,
		s.ExcludeID, s.Query, afterName, afterID, s.Limit)
	if err != nil {
		return nil, fmt.Errorf("search users: %w", mapUserError(err))
	}
	return collectUsers(rows, "search users")
}

func (r *UserRepo) UpdateProfile(ctx context.Context, id int64, upd user.ProfileUpdate) (user.User, error) {
	var email *string
	if upd.Email != nil {
		email = nullIfEmpty(*upd.Email)
	}
	row := r.pool.QueryRow(ctx,
		`UPDATE users
		 SET name = COALESCE($2, name),
		     email = CASE WHEN $3 THEN $4 ELSE email END
		 WHERE id = $1
		 RETURNING `+userColumns,
		id, upd.Name, upd.Email != nil, email)
	u, err := scanUser(row)
	if err != nil {
		return user.User{}, fmt.Errorf("update profile: %w", mapUserError(err))
	}
	return u, nil
}

func (r *UserRepo) SetPasswordHash(ctx context.Context, id int64, hash string) error {
	tag, err := r.pool.Exec(ctx, `UPDATE users SET password_hash = $2 WHERE id = $1`, id, hash)
	if err != nil {
		return fmt.Errorf("set password hash: %w", mapUserError(err))
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("set password hash: %w", user.ErrNotFound)
	}
	return nil
}

// collectUsers читает все строки и закрывает rows.
func collectUsers(rows pgx.Rows, op string) ([]user.User, error) {
	defer rows.Close()
	out := []user.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("%s: scan: %w", op, err)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", op, mapUserError(err))
	}
	return out, nil
}
