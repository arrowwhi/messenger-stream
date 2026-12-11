package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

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

// GuestAuthenticator проверяет токен гостя звонка (guestBearer). Реализацию
// подставит задача гостевых сессий (этап 7); пока порт nil и гость получает
// 401. Неверный или погасший токен — user.ErrUnauthorized.
type GuestAuthenticator interface {
	AuthenticateGuest(ctx context.Context, token string) (Guest, error)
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
var PublicOperations = []Operation{
	{ID: "register", Method: http.MethodPost, Path: "/api/auth/register"},
	{ID: "login", Method: http.MethodPost, Path: "/api/auth/login"},
	{ID: "getInvitePreview", Method: http.MethodGet, Path: "/api/invites/by-code/{code}"},
	{ID: "getGuestLinkPreview", Method: http.MethodGet, Path: "/api/guest/{token}"},
	{ID: "createGuestSession", Method: http.MethodPost, Path: "/api/guest/{token}/session"},
}

// GuestOperations — операции, доступные и пользователю, и гостю: в
// api/openapi.yaml в их security есть guestBearer. Тест сверяет список с
// контрактом. Остальные операции заголовок Authorization не читают.
var GuestOperations = []Operation{
	{ID: "getIceServers", Method: http.MethodGet, Path: "/api/calls/ice"},
}

// matches сообщает, что запрос попал в одну из операций ops. Шаблон маршрута
// берётся из контекста chi: middleware подключается к группе маршрутов,
// поэтому к моменту вызова маршрут уже найден.
func matches(r *http.Request, ops []Operation) bool {
	rctx := chi.RouteContext(r.Context())
	if rctx == nil {
		return false
	}
	pattern := rctx.RoutePattern()
	for _, op := range ops {
		if op.Method == r.Method && op.Path == pattern {
			return true
		}
	}
	return false
}

// Session — middleware группы маршрутов API: публичные операции пропускает
// как есть, операции из GuestOperations открывает сессии или гостю (см.
// sessionOrGuest), остальным требует действующую сессию (см. RequireSession).
// Подключается до разбора параметров и тела, поэтому запрос без сессии
// получает 401 раньше, чем 400 за кривое тело. guests может быть nil — тогда
// гостевой вход выключен.
func Session(a Authenticator, guests GuestAuthenticator, cookies Cookies) func(http.Handler) http.Handler {
	require := RequireSession(a, cookies)
	return func(next http.Handler) http.Handler {
		protected := require(next)
		guestOrSession := sessionOrGuest(a, guests, cookies, next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case matches(r, PublicOperations):
				next.ServeHTTP(w, r)
			case matches(r, GuestOperations):
				guestOrSession.ServeHTTP(w, r)
			default:
				protected.ServeHTTP(w, r)
			}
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
			p, token, renewed, err := authenticateSession(r, a)
			if err != nil {
				writeAuthError(w, r, err, "authenticate session failed")
				return
			}
			serveWithPrincipal(w, r, next, cookies, p, token, renewed)
		})
	}
}

// sessionOrGuest — вход для GuestOperations: сначала cookie-сессия, как в
// RequireSession; если её нет или она недействительна, а в запросе есть
// «Authorization: Bearer <токен>» и порт гостей подключён, — проверка гостя,
// и гость кладётся в контекст (GuestFrom). Иначе 401.
func sessionOrGuest(a Authenticator, guests GuestAuthenticator, cookies Cookies, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, token, renewed, err := authenticateSession(r, a)
		switch {
		case err == nil:
			serveWithPrincipal(w, r, next, cookies, p, token, renewed)
			return
		case !errors.Is(err, user.ErrUnauthorized):
			writeAuthError(w, r, err, "authenticate session failed")
			return
		}

		bearer, ok := bearerToken(r)
		if !ok || guests == nil {
			writeError(w, r, http.StatusUnauthorized, dto.ErrorCodeUnauthorized, converter.MsgUnauthorized)
			return
		}
		g, err := guests.AuthenticateGuest(r.Context(), bearer)
		if err != nil {
			writeAuthError(w, r, err, "authenticate guest failed")
			return
		}
		next.ServeHTTP(w, r.WithContext(WithGuest(r.Context(), g)))
	})
}

// authenticateSession проверяет токен из cookie stream_session (пустой, если
// cookie нет — тогда Authenticate отвечает ErrUnauthorized).
func authenticateSession(r *http.Request, a Authenticator) (p auth.Principal, token string, renewed bool, err error) {
	if c, cerr := r.Cookie(SessionCookieName); cerr == nil {
		token = c.Value
	}
	p, renewed, err = a.Authenticate(r.Context(), token)
	return p, token, renewed, err
}

// serveWithPrincipal кладёт пользователя и сессию в контекст и, если сессию
// продлили, перевыставляет cookie.
func serveWithPrincipal(w http.ResponseWriter, r *http.Request, next http.Handler, cookies Cookies,
	p auth.Principal, token string, renewed bool,
) {
	if renewed {
		w.Header().Add("Set-Cookie", cookies.Session(token))
	}
	next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p.User, p.Session)))
}

// writeAuthError отвечает на неудачную проверку сессии или гостя:
// user.ErrUnauthorized — 401, остальное — 500 с записью в лог. В тексте ошибки
// нет токена: проверка работает только с его хешем.
func writeAuthError(w http.ResponseWriter, r *http.Request, err error, logMsg string) {
	if errors.Is(err, user.ErrUnauthorized) {
		writeError(w, r, http.StatusUnauthorized, dto.ErrorCodeUnauthorized, converter.MsgUnauthorized)
		return
	}
	logger.Error(r.Context()).Err(err).Msg(logMsg)
	writeError(w, r, http.StatusInternalServerError, dto.ErrorCodeInternal, converter.MsgInternal)
}

// bearerToken достаёт токен из «Authorization: Bearer <токен>» (схема — без
// учёта регистра). Нет заголовка или токен пустой — ok false.
func bearerToken(r *http.Request) (string, bool) {
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}
