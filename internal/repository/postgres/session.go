package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// SessionRepo — сессии в таблице sessions. Реализует user.SessionRepository.
// Сам токен не хранится — только его SHA-256.
type SessionRepo struct {
	pool *Pool
}

var _ user.SessionRepository = (*SessionRepo)(nil)

// NewSessionRepo создаёт репозиторий сессий.
func NewSessionRepo(pool *Pool) *SessionRepo {
	return &SessionRepo{pool: pool}
}

const sessionColumns = "id, user_id, token_hash, created_at, last_seen_at, expires_at"

func (r *SessionRepo) Create(ctx context.Context, s user.Session) (user.Session, error) {
	var out user.Session
	err := r.pool.QueryRow(ctx,
		`INSERT INTO sessions (user_id, token_hash, last_seen_at, expires_at)
		 VALUES ($1, $2, $3, $4)
		 RETURNING `+sessionColumns,
		s.UserID, s.TokenHash, s.LastSeenAt, s.ExpiresAt,
	).Scan(&out.ID, &out.UserID, &out.TokenHash, &out.CreatedAt, &out.LastSeenAt, &out.ExpiresAt)
	if err != nil {
		return user.Session{}, fmt.Errorf("create session: %w", mapUserError(err))
	}
	return out, nil
}

func (r *SessionRepo) ByTokenHash(ctx context.Context, hash []byte) (user.Session, error) {
	var out user.Session
	err := r.pool.QueryRow(ctx,
		`SELECT `+sessionColumns+` FROM sessions WHERE token_hash = $1`, hash,
	).Scan(&out.ID, &out.UserID, &out.TokenHash, &out.CreatedAt, &out.LastSeenAt, &out.ExpiresAt)
	if err != nil {
		return user.Session{}, fmt.Errorf("session by token: %w", mapUserError(err))
	}
	return out, nil
}

func (r *SessionRepo) Touch(ctx context.Context, id int64, lastSeenAt, expiresAt time.Time) error {
	if _, err := r.pool.Exec(ctx,
		`UPDATE sessions SET last_seen_at = $2, expires_at = $3 WHERE id = $1`,
		id, lastSeenAt, expiresAt); err != nil {
		return fmt.Errorf("touch session: %w", mapUserError(err))
	}
	return nil
}

func (r *SessionRepo) Delete(ctx context.Context, id int64) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete session: %w", mapUserError(err))
	}
	return nil
}

func (r *SessionRepo) DeleteByUser(ctx context.Context, userID int64) error {
	if _, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("delete user sessions: %w", mapUserError(err))
	}
	return nil
}

func (r *SessionRepo) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", mapUserError(err))
	}
	return tag.RowsAffected(), nil
}

func (r *SessionRepo) ActiveIDs(ctx context.Context, ids []int64, now time.Time) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx,
		`SELECT id FROM sessions WHERE id = ANY($1) AND expires_at > $2`, ids, now)
	if err != nil {
		return nil, fmt.Errorf("active sessions: %w", mapUserError(err))
	}
	active, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, fmt.Errorf("active sessions: %w", mapUserError(err))
	}
	return active, nil
}
