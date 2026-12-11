package handler

import (
	"context"
	"unicode/utf8"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// UserService — список, поиск и профили пользователей (usecase auth.Service).
type UserService interface {
	SearchUsers(ctx context.Context, me int64, query string, limit int, cursor string) (auth.UserPage, error)
	UsersByIDs(ctx context.Context, ids []int64) ([]user.User, error)
}

// Users — операция searchUsers.
type Users struct {
	svc UserService
}

// NewUsers создаёт группу обработчиков пользователей.
func NewUsers(svc UserService) *Users {
	return &Users{svc: svc}
}

// maxQueryLen — предел q (maxLength в контракте), в символах.
const maxQueryLen = 64

// SearchUsers — GET /api/users. Без ids — страница всех, кроме текущего
// (q — подстрока имени или логина); с ids — профили по списку без пагинации.
// q или cursor вместе с ids — 400.
func (h *Users) SearchUsers(ctx context.Context, req dto.SearchUsersRequestObject) (dto.SearchUsersResponseObject, error) {
	me, err := currentUser(ctx)
	if err != nil {
		return nil, err
	}
	p := req.Params

	if p.Ids != nil {
		if p.Q != nil || p.Cursor != nil {
			return nil, BadRequest("Параметры q и cursor нельзя передавать вместе с ids.")
		}
		ids := *p.Ids
		if len(ids) == 0 || len(ids) > auth.MaxUserIDs {
			return nil, BadRequest("В ids должно быть от 1 до 100 идентификаторов.")
		}
		for _, id := range ids {
			if id < 1 {
				return nil, BadRequest("Идентификаторы в ids должны быть положительными.")
			}
		}
		users, err := h.svc.UsersByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		return dto.SearchUsers200JSONResponse(converter.UserList(users, "")), nil
	}

	var query string
	if p.Q != nil {
		if utf8.RuneCountInString(*p.Q) > maxQueryLen {
			return nil, BadRequest("Слишком длинная строка поиска.")
		}
		query = *p.Q
	}
	limit, cursor, err := pageParams(p.Limit, p.Cursor)
	if err != nil {
		return nil, err
	}
	page, err := h.svc.SearchUsers(ctx, me.ID, query, limit, cursor)
	if err != nil {
		return nil, err
	}
	return dto.SearchUsers200JSONResponse(converter.UserList(page.Items, page.NextCursor)), nil
}
