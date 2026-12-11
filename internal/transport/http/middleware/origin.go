package middleware

import (
	"net/http"
	"strings"

	"github.com/arrowwhi/messenger-stream/internal/pkg/weborigin"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// Origin — защита от CSRF вместе с SameSite=Lax: на изменяющих запросах
// (POST, PUT, PATCH, DELETE) заголовок Origin обязан совпадать с origin
// PUBLIC_URL. Обе стороны нормализуются (weborigin.Normalize): регистр и явный
// порт по умолчанию (https://example.com:443) не мешают совпадению.
// Несовпадение или отсутствие заголовка — 403 origin_invalid.
//
// Если publicOrigin пуст (только dev), Origin сверяется с Host запроса
// (same-origin): так работает и прямой заход на :8080, и прокси Vite на :5173,
// который не меняет Host.
func Origin(publicOrigin string) func(http.Handler) http.Handler {
	if norm, ok := weborigin.Normalize(publicOrigin); ok {
		publicOrigin = norm
	}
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

// RequireOrigin — та же проверка Origin, что у Origin, но для любого метода.
// Ею закрыты /ws и /ws/guest: апгрейд идёт GET-запросом, а cookie сессии
// браузер отправляет и при межсайтовом открытии WebSocket. Чужой Origin или
// его отсутствие — 403 origin_invalid до апгрейда.
func RequireOrigin(publicOrigin string) func(http.Handler) http.Handler {
	if norm, ok := weborigin.Normalize(publicOrigin); ok {
		publicOrigin = norm
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if originAllowed(r, publicOrigin) {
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
	origin, ok := weborigin.Normalize(r.Header.Get("Origin"))
	if !ok {
		return false
	}
	if publicOrigin != "" {
		return origin == publicOrigin
	}
	scheme, host, _ := strings.Cut(origin, "://")
	return host == weborigin.Host(scheme, r.Host)
}
