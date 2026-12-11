package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// invalidInputPlaceholder сверяется с фиктивным хешем вместо заведомо
// невалидного пароля (пустого или длиннее 72 байт): bcrypt такой пароль не
// примет, а время ответа должно быть тем же.
const invalidInputPlaceholder = "invalid-input-placeholder"

// Login проверяет логин и пароль и открывает новую сессию.
//
// Любая неудача — user.ErrInvalidCredentials: нет такого логина, неверный
// пароль или заведомо невалидный ввод. Во всех этих случаях выполняется ровно
// одна сверка bcrypt (с фиктивным хешем, если сверять не с чем), поэтому по
// времени ответа нельзя понять, существует ли логин.
func (s *Service) Login(ctx context.Context, login, password string) (Authenticated, error) {
	login = user.NormalizeLogin(login)

	if login == "" || password == "" || len(password) > user.PasswordMaxLen {
		s.dummyCompare(invalidInputPlaceholder)
		return Authenticated{}, user.ErrInvalidCredentials
	}

	u, err := s.users.ByLogin(ctx, login)
	switch {
	case errors.Is(err, user.ErrNotFound):
		s.dummyCompare(password)
		return Authenticated{}, user.ErrInvalidCredentials
	case err != nil:
		return Authenticated{}, fmt.Errorf("login: %w", err)
	}

	if err := s.hasher.Compare(u.PasswordHash, password); err != nil {
		if errors.Is(err, user.ErrInvalidCredentials) {
			return Authenticated{}, user.ErrInvalidCredentials
		}
		return Authenticated{}, fmt.Errorf("login: %w", err)
	}

	sess, token, err := s.newSession(u.ID)
	if err != nil {
		return Authenticated{}, fmt.Errorf("login: %w", err)
	}
	created, err := s.sessions.Create(ctx, sess)
	if err != nil {
		return Authenticated{}, fmt.Errorf("login: %w", err)
	}
	return Authenticated{User: u, Session: created, Token: token}, nil
}

// dummyCompare тратит то же время, что настоящая сверка пароля. Результат не
// важен: пароль с фиктивным хешем не совпадёт.
func (s *Service) dummyCompare(password string) {
	_ = s.hasher.Compare(s.dummyHash, password)
}
