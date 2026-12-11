package middleware

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// Origin — защита от CSRF вместе с SameSite=Lax: на изменяющих запросах
// (POST, PUT, PATCH, DELETE) заголовок Origin обязан совпадать с origin
// PUBLIC_URL (publicOrigin — «схема://хост[:порт]» в нижнем регистре).
// Несовпадение или отсутствие заголовка — 403 origin_invalid.
//
// Если publicOrigin пуст (только dev), Origin сверяется с Host запроса
// (same-origin): так работает и прямой заход на :8080, и прокси Vite на :5173,
// который не меняет Host.
func Origin(publicOrigin string) func(http.Handler) http.Handler {
	publicOrigin = strings.ToLower(strings.TrimSuffix(publicOrigin, "/"))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !isUnsafeMethod(r.Method) || originAllowed(r, publicOrigin) {
				next.ServeHTTP(w, r)
				return
			}
			writeError(w, r, http.StatusForbidden, dto.ErrorCodeOriginInvalid, converter.MsgOriginInvalid)
		})
	}
}

func isUnsafeMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

func originAllowed(r *http.Request, publicOrigin string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	if publicOrigin != "" {
		return strings.EqualFold(origin, publicOrigin)
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}
