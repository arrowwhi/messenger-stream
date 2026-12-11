package auth

import (
	"context"
	"fmt"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// Команды администратора (консольные подкоманды app admin …): первый аккаунт
// без инвайта и сброс пароля.

// CreateUser создаёт пользователя без инвайта. Поля проверяются так же, как
// при регистрации (*user.ValidationError); занятый логин — user.ErrLoginTaken.
func (s *Service) CreateUser(ctx context.Context, login, name, email, password string) (user.User, error) {
	p, err := checkProfile(login, name, email, password)
	if err != nil {
		return user.User{}, err
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return user.User{}, fmt.Errorf("create user: %w", err)
	}
	u, err := s.users.Create(ctx, user.User{Login: p.login, Name: p.name, Email: p.email, PasswordHash: hash})
	if err != nil {
		return user.User{}, fmt.Errorf("create user: %w", err)
	}
	return u, nil
}

// ResetPassword задаёт пользователю новый пароль и закрывает все его сессии
// (в одной транзакции). Нет пользователя — user.ErrNotFound.
func (s *Service) ResetPassword(ctx context.Context, login, password string) (user.User, error) {
	if err := user.Fields(map[string]error{"password": user.ValidatePassword(password)}); err != nil {
		return user.User{}, err
	}
	u, err := s.users.ByLogin(ctx, user.NormalizeLogin(login))
	if err != nil {
		return user.User{}, fmt.Errorf("reset password: %w", err)
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return user.User{}, fmt.Errorf("reset password: %w", err)
	}
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.users.SetPasswordHash(ctx, u.ID, hash); err != nil {
			return err
		}
		return s.sessions.DeleteByUser(ctx, u.ID)
	})
	if err != nil {
		return user.User{}, fmt.Errorf("reset password: %w", err)
	}
	return u, nil
}
