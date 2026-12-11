package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// Principal — кто делает запрос: пользователь и его текущая сессия.
type Principal struct {
	User    user.User
	Session user.Session
}

// Authenticate проверяет токен из cookie и возвращает пользователя и сессию.
//
// Нет токена, нет сессии, нет пользователя или сессия истекла —
// user.ErrUnauthorized; истёкшая сессия при этом удаляется. Сессия продлевается
// (last_seen_at и expires_at = now + SessionTTL) не чаще раза в сутки; renewed
// сообщает, что cookie нужно выставить заново с новым сроком.
func (s *Service) Authenticate(ctx context.Context, token string) (p Principal, renewed bool, err error) {
	if token == "" {
		return Principal{}, false, user.ErrUnauthorized
	}

	sess, err := s.sessions.ByTokenHash(ctx, HashToken(token))
	switch {
	case errors.Is(err, user.ErrNotFound):
		return Principal{}, false, user.ErrUnauthorized
	case err != nil:
		return Principal{}, false, fmt.Errorf("authenticate: %w", err)
	}

	now := s.now()
	if sess.Expired(now) {
		// Ошибка удаления не мешает ответить 401: сессию уберёт фоновая чистка.
		_ = s.sessions.Delete(ctx, sess.ID)
		return Principal{}, false, user.ErrUnauthorized
	}

	u, err := s.users.ByID(ctx, sess.UserID)
	switch {
	case errors.Is(err, user.ErrNotFound):
		return Principal{}, false, user.ErrUnauthorized
	case err != nil:
		return Principal{}, false, fmt.Errorf("authenticate: %w", err)
	}

	if now.Sub(sess.LastSeenAt) >= renewInterval {
		expires := now.Add(user.SessionTTL)
		if err := s.sessions.Touch(ctx, sess.ID, now, expires); err != nil {
			return Principal{}, false, fmt.Errorf("authenticate: %w", err)
		}
		sess.LastSeenAt, sess.ExpiresAt = now, expires
		renewed = true
	}

	return Principal{User: u, Session: sess}, renewed, nil
}

// Logout удаляет только текущую сессию; другие сессии пользователя остаются.
func (s *Service) Logout(ctx context.Context, sessionID int64) error {
	if err := s.sessions.Delete(ctx, sessionID); err != nil {
		return fmt.Errorf("logout: %w", err)
	}
	return nil
}

// DeleteExpiredSessions удаляет просроченные сессии и возвращает их число.
// Вызывается фоновым циклом из internal/app.
func (s *Service) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	n, err := s.sessions.DeleteExpired(ctx, s.now())
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	return n, nil
}

// ActiveSessions — те из ids, сессии которых есть и не истекли (порядок не
// задан). Хаб WebSocket раз в несколько минут сверяет так сессии живых
// соединений: исчезнувшие (выход, сброс пароля командой администратора,
// истечение, фоновая чистка) закрываются.
func (s *Service) ActiveSessions(ctx context.Context, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	active, err := s.sessions.ActiveIDs(ctx, ids, s.now())
	if err != nil {
		return nil, fmt.Errorf("active sessions: %w", err)
	}
	return active, nil
}
