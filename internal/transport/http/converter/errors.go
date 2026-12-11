package converter

import (
	"errors"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// FieldErrorCode переводит ошибку проверки поля из домена в код контракта.
// ok — false, если ошибка не относится к проверке полей.
func FieldErrorCode(err error) (code dto.FieldErrorCode, ok bool) {
	switch {
	case errors.Is(err, field.ErrRequired):
		return dto.FieldErrorCodeRequired, true
	case errors.Is(err, field.ErrTooShort):
		return dto.FieldErrorCodeTooShort, true
	case errors.Is(err, field.ErrTooLong):
		return dto.FieldErrorCodeTooLong, true
	case errors.Is(err, field.ErrInvalidFormat):
		return dto.FieldErrorCodeInvalidFormat, true
	case errors.Is(err, field.ErrInvalid):
		return dto.FieldErrorCodeInvalid, true
	}
	return "", false
}

// Error собирает конверт ошибки. fields — коды ошибок по полям (может быть nil).
func Error(code dto.ErrorCode, message string, fields map[string]dto.FieldErrorCode) dto.Error {
	body := dto.ErrorBody{Code: code, Message: message}
	if len(fields) > 0 {
		f := make(map[string]dto.FieldErrorCode, len(fields))
		for k, v := range fields {
			f[k] = v
		}
		body.Fields = &f
	}
	return dto.Error{Error: body}
}
