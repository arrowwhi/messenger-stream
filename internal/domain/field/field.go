// Package field — общие для доменных пакетов ошибки проверки полей и проверка
// длины строки. Транспорт переводит ошибки в коды FieldErrorCode контракта
// (api/openapi.yaml). Только стандартная библиотека.
package field

import (
	"errors"
	"unicode/utf8"
)

// Ошибки проверки значения поля.
var (
	ErrRequired      = errors.New("value is required")
	ErrTooShort      = errors.New("value is too short")
	ErrTooLong       = errors.New("value is too long")
	ErrInvalidFormat = errors.New("value has invalid format")
	ErrInvalid       = errors.New("value is not allowed")
	// ErrNotFound — значение ссылается на несуществующий объект (пользователь,
	// сообщение).
	ErrNotFound = errors.New("referenced object not found")
	// ErrNotMember — указанный пользователь не участник чата.
	ErrNotMember = errors.New("user is not a chat member")
	// ErrSelf — нельзя указать самого себя.
	ErrSelf = errors.New("value refers to oneself")
)

// Length проверяет длину строки в символах Unicode: пустая — ErrRequired,
// короче minLen — ErrTooShort, длиннее maxLen — ErrTooLong.
func Length(s string, minLen, maxLen int) error {
	n := utf8.RuneCountInString(s)
	switch {
	case n == 0:
		return ErrRequired
	case n < minLen:
		return ErrTooShort
	case n > maxLen:
		return ErrTooLong
	}
	return nil
}
