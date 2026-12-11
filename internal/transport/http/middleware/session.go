package middleware

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// Authenticator проверяет токен сессии (реализует usecase auth.Service).
// renewed — сессию продлили, cookie нужно выставить заново.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (p auth.Principal, renewed bool, err error)
}

// Operation — операция контракта: operationId, метод и шаблон пути, как в
// api/openapi.yaml (он же шаблон маршрута chi).
type Operation struct {
	ID     string
	Method string
	Path   string
}

// PublicOperations — операции без сессии: в api/openapi.yaml у них
// `security: []`. Единственное место, где перечислены исключения; тест сверяет
// список с контрактом.
//
// GET /api/calls/ice в контракте доступен и гостю (guestBearer), но гостевой
// вход подключит задача звонков (этап 4/7); до тех пор эндпоинт требует сессию.
var PublicOperations = []Operation{
	{ID: "register", Method: http.MethodPost, Path: "/api/auth/register"},
	{ID: "login", Method: http.MethodPost, Path: "/api/auth/login"},
	{ID: "getInvitePreview", Method: http.MethodGet, Path: "/api/invites/by-code/{code}"},
	{ID: "getGuestLinkPreview", Method: http.MethodGet, Path: "/api/guest/{token}"},
	{ID: "createGuestSession", Method: http.MethodPost, Path: "/api/guest/{token}/session"},
}

// isPublic сообщает, что запрос попал в публичную операцию. Шаблон маршрута
// берётся из контекста chi: middleware подключается к группе маршрутов,
// поэтому к моменту вызова маршрут уже найден.
func isPublic(r *http.Request) bool {
	rctx := chi.RouteContext(r.Context())
	if rctx == nil {
		return false
	}
	pattern := rctx.RoutePattern()
	for _, op := range PublicOperations {
		if op.Method == r.Method && op.Path == pattern {
			return true
		}
	}
	return false
}

// Session — middleware группы маршрутов API: для непубличных операций требует
// действующую сессию (см. RequireSession), публичные пропускает как есть.
// Подключается до разбора параметров и тела, поэтому запрос без сессии
// получает 401 раньше, чем 400 за кривое тело.
func Session(a Authenticator, cookies Cookies) func(http.Handler) http.Handler {
	require := RequireSession(a, cookies)
	return func(next http.Handler) http.Handler {
		protected := require(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isPublic(r) {
				next.ServeHTTP(w, r)
				return
			}
			protected.ServeHTTP(w, r)
		})
	}
}

// RequireSession читает cookie stream_session, проверяет сессию и кладёт
// пользователя и сессию в контекст (UserFrom, SessionFrom). Нет сессии —
// 401 unauthorized. Если сессию продлили, перевыставляет cookie заголовком
// Set-Cookie с новым сроком. Обычный func(http.Handler) http.Handler — им же
// закрывается /ws.
func RequireSession(a Authenticator, cookies Cookies) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var token string
			if c, err := r.Cookie(SessionCookieName); err == nil {
				token = c.Value
			}

			p, renewed, err := a.Authenticate(r.Context(), token)
			switch {
			case errors.Is(err, user.ErrUnauthorized):
				writeError(w, r, http.StatusUnauthorized, dto.ErrorCodeUnauthorized, converter.MsgUnauthorized)
				return
			case err != nil:
				// В тексте ошибки нет токена: usecase работает только с его хешем.
				logger.Error(r.Context()).Err(err).Msg("authenticate session failed")
				writeError(w, r, http.StatusInternalServerError, dto.ErrorCodeInternal, converter.MsgInternal)
				return
			}

			if renewed {
				w.Header().Add("Set-Cookie", cookies.Session(token))
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p.User, p.Session)))
		})
	}
}
