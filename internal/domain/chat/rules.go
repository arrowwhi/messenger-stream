package chat

import (
	"errors"
	"strings"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

// Лимиты из контракта API.
const (
	TextMaxLen  = 4000
	TitleMaxLen = 64

	// HistoryDefaultLimit и HistoryMaxLimit — размер страницы истории.
	HistoryDefaultLimit = 50
	HistoryMaxLimit     = 100
)

// ErrSelfChat — личный чат с самим собой.
var ErrSelfChat = errors.New("direct chat with oneself")

// NormalizeText обрезает крайние пробельные символы текста сообщения.
func NormalizeText(text string) string {
	return strings.TrimSpace(text)
}

// ValidateText проверяет нормализованный текст сообщения: 1–4000 символов.
func ValidateText(text string) error {
	return field.Length(text, 1, TextMaxLen)
}

// NormalizeTitle обрезает крайние пробелы в названии группы.
func NormalizeTitle(title string) string {
	return strings.TrimSpace(title)
}

// ValidateTitle проверяет нормализованное название группы: 1–64 символа.
func ValidateTitle(title string) error {
	return field.Length(title, 1, TitleMaxLen)
}

// ValidateEmoji проверяет, что реакция из набора.
func ValidateEmoji(e Emoji) error {
	if !e.Valid() {
		return field.ErrInvalid
	}
	return nil
}

// DirectPair упорядочивает пару личного чата: lo < hi.
func DirectPair(a, b int64) (lo, hi int64, err error) {
	switch {
	case a == b:
		return 0, 0, ErrSelfChat
	case a < b:
		return a, b, nil
	default:
		return b, a, nil
	}
}

// AdvanceReadPointer возвращает новый указатель прочтения: он только растёт.
// changed — false, если запрошенное значение не больше текущего.
func AdvanceReadPointer(current, requested int64) (next int64, changed bool) {
	if requested <= current {
		return current, false
	}
	return requested, true
}

// IsReadByOthers сообщает, показывать ли своё сообщение «прочитанным»: в
// личном чате — прочёл собеседник, в группе — хотя бы один участник.
func IsReadByOthers(messageID, othersLastReadMessageID int64) bool {
	return messageID <= othersLastReadMessageID
}
