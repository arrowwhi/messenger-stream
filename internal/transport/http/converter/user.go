package converter

import (
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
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

// Me — профиль текущего пользователя с его email.
func Me(u user.User) dto.Me {
	me := dto.Me{Id: u.ID, Login: u.Login, Name: u.Name}
	if u.Email != "" {
		email := openapi_types.Email(u.Email)
		me.Email = &email
	}
	return me
}

// Invite — свой инвайт. usedBy — профиль зарегистрировавшегося (nil у активного).
// Отозванные инвайты в API не попадают — их отфильтровывает usecase.
func Invite(i user.Invite, usedBy *user.User) dto.Invite {
	out := dto.Invite{
		Id:        i.ID,
		Code:      i.Code,
		Status:    dto.InviteStatusActive,
		CreatedAt: i.CreatedAt,
	}
	if i.Status() == user.InviteUsed {
		out.Status = dto.InviteStatusUsed
		out.UsedAt = i.UsedAt
		if usedBy != nil {
			u := User(*usedBy)
			out.UsedBy = &u
		}
	}
	return out
}
