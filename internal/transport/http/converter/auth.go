package converter

import (
	"errors"
	"net/http"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// Тексты ошибок для человека (контракт: message на русском).
const (
	MsgBadRequest         = "Некорректный запрос."
	MsgUnauthorized       = "Нужно войти."
	MsgInvalidCredentials = "Неверный логин или пароль." //nolint:gosec // текст ошибки, не учётные данные
	MsgOriginInvalid      = "Запрос с чужого сайта отклонён."
	MsgNotFound           = "Не найдено."
	MsgInviteInvalid      = "Приглашение недействительно."
	MsgLoginTaken         = "Логин занят."
	MsgInviteUsed         = "Приглашение уже использовано."
	MsgInviteLimit        = "Активных приглашений не может быть больше 20."
	MsgValidationFailed   = "Проверьте поля."
	MsgInternal           = "Что-то пошло не так. Попробуйте ещё раз."
)

// UserError переводит ошибку сценариев доступа (domain/user, usecase/auth) в
// статус и тело ошибки контракта. ok — false, если ошибка незнакомая (это 500).
func UserError(err error) (status int, body dto.Error, ok bool) {
	var ve *user.ValidationError
	switch {
	case errors.As(err, &ve):
		return http.StatusUnprocessableEntity, Error(dto.ErrorCodeValidationFailed, MsgValidationFailed, ValidationFields(ve)), true
	case errors.Is(err, user.ErrUnauthorized):
		return http.StatusUnauthorized, Error(dto.ErrorCodeUnauthorized, MsgUnauthorized, nil), true
	case errors.Is(err, user.ErrInvalidCredentials):
		return http.StatusUnauthorized, Error(dto.ErrorCodeInvalidCredentials, MsgInvalidCredentials, nil), true
	case errors.Is(err, user.ErrInviteInvalid):
		return http.StatusNotFound, Error(dto.ErrorCodeInviteInvalid, MsgInviteInvalid, nil), true
	case errors.Is(err, user.ErrNotFound):
		return http.StatusNotFound, Error(dto.ErrorCodeNotFound, MsgNotFound, nil), true
	case errors.Is(err, user.ErrLoginTaken):
		return http.StatusConflict, Error(dto.ErrorCodeLoginTaken, MsgLoginTaken,
			map[string]dto.FieldErrorCode{"login": dto.FieldErrorCodeTaken}), true
	case errors.Is(err, user.ErrInviteUsed):
		return http.StatusConflict, Error(dto.ErrorCodeInviteUsed, MsgInviteUsed, nil), true
	case errors.Is(err, user.ErrInviteLimit):
		return http.StatusConflict, Error(dto.ErrorCodeInviteLimit, MsgInviteLimit, nil), true
	case errors.Is(err, auth.ErrInvalidCursor):
		return http.StatusBadRequest, Error(dto.ErrorCodeBadRequest, "Некорректный курсор страницы.", nil), true
	}
	return 0, dto.Error{}, false
}

// ValidationFields переводит ошибки полей домена в коды контракта. Поле с
// незнакомой ошибкой получает код invalid.
func ValidationFields(ve *user.ValidationError) map[string]dto.FieldErrorCode {
	out := make(map[string]dto.FieldErrorCode, len(ve.Fields))
	for name, err := range ve.Fields {
		code, ok := FieldErrorCode(err)
		if !ok {
			code = dto.FieldErrorCodeInvalid
		}
		out[name] = code
	}
	return out
}

// InviteList — страница своих инвайтов. next — курсор следующей страницы
// (пусто — null).
func InviteList(items []user.InviteWithUser, next string) (dto.InviteList, error) {
	out := dto.InviteList{Items: make([]dto.Invite, 0, len(items)), NextCursor: pageCursorOrNull(next)}
	for _, it := range items {
		inv, err := Invite(it.Invite, it.UsedBy)
		if err != nil {
			return dto.InviteList{}, err
		}
		out.Items = append(out.Items, inv)
	}
	return out, nil
}

// UserList — страница пользователей; next пуст — null.
func UserList(users []user.User, next string) dto.UserList {
	return dto.UserList{Items: Users(users), NextCursor: pageCursorOrNull(next)}
}

// pageCursorOrNull — курсор следующей страницы: пустая строка становится null.
func pageCursorOrNull(next string) *dto.NextCursor {
	if next == "" {
		return nil
	}
	return &next
}
