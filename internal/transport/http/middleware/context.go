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
