package handler

import (
	"context"
	"unicode/utf8"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
)

// API — корневой обработчик strict-сервера: реализует dto.StrictServerInterface
// целиком.
//
// Группы обработчиков (Auth, Invites, Users, ICE…) встраиваются на первом уровне,
// заглушка Unimplemented — на втором (через fallback). По правилу глубины Go
// метод группы перекрывает одноимённый метод заглушки, а всё, что ещё не
// реализовано, отвечает 501.
//
// Как подключить новую группу (например, звонки): объявить тип с методами
// операций (как `type Chats struct{…}` в chats.go), добавить сюда поле
// и заполнить его при сборке API (transport/http/api_routes.go).
// Две группы с одним и тем же методом на первом уровне — ошибка компиляции
// (неоднозначный селектор), так что пересечения сразу видны.
type API struct {
	*Auth
	*Invites
	*Users
	*ICE
	*Chats
	*GuestLinks
	*Guests

	fallback
}

// fallback прячет Unimplemented на второй уровень встраивания.
type fallback struct {
	Unimplemented
}

var _ dto.StrictServerInterface = (*API)(nil)

// currentUser — пользователь из контекста (его кладёт middleware сессии).
// Его нет только если операцию по ошибке пометили публичной.
func currentUser(ctx context.Context) (user.User, error) {
	u, ok := middleware.UserFrom(ctx)
	if !ok {
		return user.User{}, user.ErrUnauthorized
	}
	return u, nil
}

// Пределы параметров страниц (components/parameters в api/openapi.yaml):
// strict-сервер схему не проверяет, поэтому это делает обработчик.
const (
	maxPageLimit = 100
	maxCursorLen = 256
)

// pageParams проверяет limit и cursor: limit 1–100 (nil — по умолчанию),
// cursor не длиннее 256 символов. Иначе — 400.
func pageParams(limit *int, cursor *string) (int, string, error) {
	var (
		l int
		c string
	)
	if limit != nil {
		if *limit < 1 || *limit > maxPageLimit {
			return 0, "", BadRequest("Параметр limit должен быть от 1 до 100.")
		}
		l = *limit
	}
	if cursor != nil {
		if utf8.RuneCountInString(*cursor) > maxCursorLen {
			return 0, "", BadRequest("Слишком длинный курсор.")
		}
		c = *cursor
	}
	return l, c, nil
}
