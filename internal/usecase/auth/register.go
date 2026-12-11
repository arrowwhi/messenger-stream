package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// inviteCodeRe — формат кода инвайта, как CHECK в схеме и InviteCode в контракте.
var inviteCodeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// RegisterInput — регистрация по инвайту. Поля как пришли от клиента:
// нормализует их сервис.
type RegisterInput struct {
	InviteCode string
	Login      string
	Name       string
	Email      string
	Password   string
}

// profile — нормализованные и проверенные поля нового пользователя.
type profile struct {
	login, name, email string
}

// checkProfile нормализует логин, имя и email, проверяет их и пароль.
// Ошибки по полям — *user.ValidationError с именами полей контракта.
func checkProfile(login, name, email, password string) (profile, error) {
	p := profile{
		login: user.NormalizeLogin(login),
		name:  user.NormalizeName(name),
		email: strings.TrimSpace(email),
	}
	err := user.Fields(map[string]error{
		"login":    user.ValidateLogin(p.login),
		"name":     user.ValidateName(p.name),
		"email":    user.ValidateEmail(p.email),
		"password": user.ValidatePassword(password),
	})
	return p, err
}

// Register создаёт аккаунт по инвайту и сразу открывает сессию.
//
// Порядок: проверка полей → быстрая проверка инвайта без блокировки (чтобы не
// тратить bcrypt на мёртвый инвайт) → bcrypt вне транзакции → транзакция:
// блокировка активного инвайта, создание пользователя, погашение инвайта,
// сессия. Занятый логин откатывает транзакцию — инвайт остаётся активным.
// Использованный, отозванный и несуществующий инвайт неразличимы —
// user.ErrInviteInvalid.
func (s *Service) Register(ctx context.Context, in RegisterInput) (Authenticated, error) {
	p, err := checkProfile(in.Login, in.Name, in.Email, in.Password)
	if err != nil {
		return Authenticated{}, err
	}

	if _, err := s.activeInvite(ctx, in.InviteCode); err != nil {
		return Authenticated{}, err
	}

	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return Authenticated{}, fmt.Errorf("register: %w", err)
	}

	sess, token, err := s.newSession(0)
	if err != nil {
		return Authenticated{}, fmt.Errorf("register: %w", err)
	}

	var out Authenticated
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		inv, err := s.invites.LockActiveByCode(ctx, in.InviteCode)
		if err != nil {
			return err
		}
		u, err := s.users.Create(ctx, user.User{
			Login:        p.login,
			Name:         p.name,
			Email:        p.email,
			PasswordHash: hash,
		})
		if err != nil {
			return err
		}
		if err := s.invites.MarkUsed(ctx, inv.ID, u.ID, sess.LastSeenAt); err != nil {
			return err
		}
		toCreate := sess
		toCreate.UserID = u.ID
		created, err := s.sessions.Create(ctx, toCreate)
		if err != nil {
			return err
		}
		out = Authenticated{User: u, Session: created, Token: token}
		return nil
	})
	if err != nil {
		return Authenticated{}, fmt.Errorf("register: %w", err)
	}
	return out, nil
}

// activeInvite находит активный инвайт по коду без блокировки: проверяет
// формат и состояние. Неактивный или несуществующий — user.ErrInviteInvalid.
func (s *Service) activeInvite(ctx context.Context, code string) (user.Invite, error) {
	if !inviteCodeRe.MatchString(code) {
		return user.Invite{}, user.ErrInviteInvalid
	}
	inv, err := s.invites.ByCode(ctx, code)
	switch {
	case errors.Is(err, user.ErrNotFound):
		return user.Invite{}, user.ErrInviteInvalid
	case err != nil:
		return user.Invite{}, fmt.Errorf("check invite: %w", err)
	case inv.Status() != user.InviteActive:
		return user.Invite{}, user.ErrInviteInvalid
	}
	return inv, nil
}
