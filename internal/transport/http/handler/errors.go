package handler

import (
	"errors"
	"net/http"

	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// Ошибки обработчиков strict-сервера. Обработчик возвращает успешный ответ
// типом из dto, а любую неудачу — ошибкой; в ответ её переводит
// ResponseErrorHandler: доменные ошибки — статусом и кодом контракта,
// незнакомые — 500 internal с записью в лог.

// ErrNotImplemented — операция контракта ещё не реализована (Unimplemented).
var ErrNotImplemented = errors.New("operation is not implemented")

// msgNotImplemented — текст ответа 501. Своего кода в контракте нет, поэтому
// code — internal, а смысл передаёт статус и текст.
const msgNotImplemented = "Эта функция пока не реализована."

// badRequestError — запрос понятен по форме, но параметры несовместимы или вне
// допустимых значений (400 bad_request).
type badRequestError struct {
	message string
}

func (e *badRequestError) Error() string { return "bad request: " + e.message }

// BadRequest — ошибка 400 bad_request с текстом для человека.
func BadRequest(message string) error {
	return &badRequestError{message: message}
}

// errorMappers переводят ошибки сценариев в ответы контракта. Новая группа
// сценариев (чаты, звонки) добавляет сюда свой маппер из converter.
var errorMappers = []func(error) (int, dto.Error, bool){
	converter.UserError,
}

// RequestErrorHandler — strict-сервер не смог разобрать тело запроса (не JSON,
// не те типы): 400 bad_request. Текст ошибки и тело в лог не пишутся.
func RequestErrorHandler(w http.ResponseWriter, r *http.Request, _ error) {
	WriteError(w, r, http.StatusBadRequest, dto.ErrorCodeBadRequest, converter.MsgBadRequest)
}

// ParamErrorHandler — обёртка chi не смогла разобрать параметры пути или
// запроса: 400 bad_request.
func ParamErrorHandler(w http.ResponseWriter, r *http.Request, _ error) {
	WriteError(w, r, http.StatusBadRequest, dto.ErrorCodeBadRequest, converter.MsgBadRequest)
}

// ResponseErrorHandler переводит ошибку обработчика в ответ контракта.
func ResponseErrorHandler(w http.ResponseWriter, r *http.Request, err error) {
	var bad *badRequestError
	switch {
	case errors.As(err, &bad):
		WriteError(w, r, http.StatusBadRequest, dto.ErrorCodeBadRequest, bad.message)
		return
	case errors.Is(err, ErrNotImplemented):
		WriteError(w, r, http.StatusNotImplemented, dto.ErrorCodeInternal, msgNotImplemented)
		return
	}
	for _, mapErr := range errorMappers {
		if status, body, ok := mapErr(err); ok {
			writeErrorBody(w, r, status, body)
			return
		}
	}
	// Текст ошибки — из usecase и репозиториев: без паролей, токенов и тел запросов.
	logger.Error(r.Context()).Err(err).Str("method", r.Method).Str("path", r.URL.Path).Msg("request failed")
	WriteError(w, r, http.StatusInternalServerError, dto.ErrorCodeInternal, converter.MsgInternal)
}
