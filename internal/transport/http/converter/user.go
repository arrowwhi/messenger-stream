package converter

import (
	"context"
	"errors"
	"fmt"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// User — публичный профиль: без email и хеша пароля.
func User(u user.User) dto.User {
	return dto.User{Id: u.ID, Login: u.Login, Name: u.Name}
}

// Users переводит список пользователей.
func Users(us []user.User) []dto.User {
	out := make([]dto.User, 0, len(us))
	for _, u := range us {
		out = append(out, User(u))
	}
	return out
}

// Me — профиль текущего пользователя с его email. ctx — для записи в лог.
//
// Email, который не сериализуется (сохранён до ужесточения user.ValidateEmail
// или вписан в базу руками), отдаётся как null: иначе сериализация ответа
// падает и пользователь не может даже войти. Значение в лог не пишется.
func Me(ctx context.Context, u user.User) dto.Me {
	me := dto.Me{Id: u.ID, Login: u.Login, Name: u.Name}
	if u.Email == "" {
		return me
	}
	email := openapi_types.Email(u.Email)
	if _, err := email.MarshalJSON(); err != nil || user.ValidateEmail(u.Email) != nil {
		logger.Warn(ctx).Int64("user_id", u.ID).Msg("stored email is not serializable, returning null")
		return me
	}
	me.Email = &email
	return me
}

// ErrInviteRevoked — отозванный инвайт в API не отдаётся (в схеме нет такого
// статуса); его должен отфильтровать usecase.
var ErrInviteRevoked = errors.New("revoked invite is not exposed in API")

// Invite — свой инвайт. usedBy — профиль зарегистрировавшегося (nil у активного).
// Для отозванного инвайта — ErrInviteRevoked.
func Invite(i user.Invite, usedBy *user.User) (dto.Invite, error) {
	out := dto.Invite{
		Id:        i.ID,
		Code:      i.Code,
		CreatedAt: i.CreatedAt,
	}
	switch i.Status() {
	case user.InviteActive:
		out.Status = dto.InviteStatusActive
	case user.InviteUsed:
		out.Status = dto.InviteStatusUsed
		out.UsedAt = i.UsedAt
		if usedBy != nil {
			u := User(*usedBy)
			out.UsedBy = &u
		}
	case user.InviteRevoked:
		return dto.Invite{}, fmt.Errorf("invite %d: %w", i.ID, ErrInviteRevoked)
	default:
		return dto.Invite{}, fmt.Errorf("invite %d: unknown status %q", i.ID, i.Status())
	}
	return out, nil
}
