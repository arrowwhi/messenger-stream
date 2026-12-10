// Package handler — HTTP-обработчики: разбирают запрос, вызывают usecase и
// пишут ответ. Бизнес-логики здесь нет; структуры запросов и ответов — в
// пакете dto, преобразования domain ↔ dto — в пакете converter.
package handler

import (
	"encoding/json"
	"net/http"

	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
)

// Коды ошибок API — стабильные строки, на которые опирается фронтенд.
// Список пополняется вместе с API (этап 1 и дальше).
const (
	CodeNotFound = "not_found"
)

// errorResponse — единый формат ошибки API: {"error": {"code": "...", "message": "..."}}.
type errorResponse struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteJSON пишет тело как JSON с указанным статусом. body == nil — пустое тело.
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)

	if body == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		// Заголовки уже ушли — остаётся только зафиксировать факт.
		logger.Warn(r.Context()).Err(err).Msg("encode response failed")
	}
}

// WriteError пишет ошибку API. message показывается пользователю, поэтому
// в нём не должно быть внутренних подробностей — они остаются в логе.
func WriteError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	WriteJSON(w, r, status, errorResponse{Error: errorBody{Code: code, Message: message}})
}

// APINotFound отвечает на неизвестные адреса под /api: JSON, а не страница
// фронтенда, чтобы клиент API получил понятную ошибку.
func APINotFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotFound, CodeNotFound, "Метод API не найден")
}
