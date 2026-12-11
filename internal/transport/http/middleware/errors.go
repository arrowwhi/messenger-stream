package middleware

import (
	"encoding/json"
	"net/http"

	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// writeError отвечает ошибкой в едином формате контракта
// {"error": {"code", "message"}}. Своя копия, потому что пакет handler
// импортирует middleware (контекст, cookie), а не наоборот.
func writeError(w http.ResponseWriter, r *http.Request, status int, code dto.ErrorCode, message string) {
	writeBody(w, r, status, converter.Error(code, message, nil))
}

// writeBody пишет готовый конверт ошибки.
func writeBody(w http.ResponseWriter, r *http.Request, status int, body dto.Error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		logger.Warn(r.Context()).Err(err).Msg("encode error response failed")
	}
}
