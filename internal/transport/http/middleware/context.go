package middleware

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// principalKey — ключ контекста для текущего пользователя и сессии.
type principalKey struct{}

type principal struct {
	user    user.User
	session user.Session
}

// WithPrincipal кладёт пользователя и его текущую сессию в контекст запроса.
// Нужен middleware сессии и тестам обработчиков.
func WithPrincipal(ctx context.Context, u user.User, s user.Session) context.Context {
	return context.WithValue(ctx, principalKey{}, principal{user: u, session: s})
}

// UserFrom возвращает текущего пользователя; ok — false у публичных операций
// и без сессии.
func UserFrom(ctx context.Context) (user.User, bool) {
	p, ok := ctx.Value(principalKey{}).(principal)
	return p.user, ok
}

// SessionFrom возвращает текущую сессию (её закрывает logout).
func SessionFrom(ctx context.Context) (user.Session, bool) {
	p, ok := ctx.Value(principalKey{}).(principal)
	return p.session, ok
}

// Guest — гость звонка, вошедший по токену guestBearer.
type Guest struct {
	// ID — стабильный идентификатор гостя на время звонка, без двоеточия
	// (он попадает в имя TURN «<срок>:g-<ID>»; с двоеточием GET /api/calls/ice
	// ответит 500 — это ошибка реализации порта, а не клиента).
	ID string
}

// guestKey — ключ контекста для гостя.
type guestKey struct{}

// WithGuest кладёт гостя в контекст запроса. Нужен middleware сессии и
// тестам обработчиков.
func WithGuest(ctx context.Context, g Guest) context.Context {
	return context.WithValue(ctx, guestKey{}, g)
}

// GuestFrom возвращает гостя; ok — false, если запрос пришёл не от гостя.
func GuestFrom(ctx context.Context) (Guest, bool) {
	g, ok := ctx.Value(guestKey{}).(Guest)
	return g, ok
}
