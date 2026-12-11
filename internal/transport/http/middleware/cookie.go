package middleware

import (
	"net/http"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// SessionCookieName — имя cookie сессии (cookieAuth в api/openapi.yaml).
const SessionCookieName = "stream_session"

// Cookies собирает заголовки Set-Cookie сессии. Secure — когда PUBLIC_URL
// начинается с https (в dev по http браузер иначе не вернёт cookie).
type Cookies struct {
	Secure bool
}

// Session — заголовок Set-Cookie с токеном:
// stream_session=<токен>; Path=/; HttpOnly; SameSite=Lax; Max-Age=2592000[; Secure].
func (c Cookies) Session(token string) string {
	return c.cookie(token, int(user.SessionTTL/time.Second))
}

// Clear — заголовок Set-Cookie, стирающий cookie сессии (те же атрибуты, Max-Age=0).
func (c Cookies) Clear() string {
	return c.cookie("", -1)
}

// cookie собирает заголовок. maxAge < 0 даёт Max-Age=0 (удалить cookie) —
// так устроен net/http.
func (c Cookies) cookie(value string, maxAge int) string {
	// Secure зависит от PUBLIC_URL: в dev по http браузер не вернёт Secure-cookie.
	ck := &http.Cookie{ //nolint:gosec // HttpOnly и SameSite стоят всегда, Secure — по конфигу
		Name:     SessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   c.Secure,
		SameSite: http.SameSiteLaxMode,
	}
	return ck.String()
}
