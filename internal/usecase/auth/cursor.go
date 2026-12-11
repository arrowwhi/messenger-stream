package auth

import (
	"encoding/base64"
	"encoding/json"
)

// Размер страницы списков (как Limit в контракте).
const (
	DefaultPageLimit = 50
	MaxPageLimit     = 100
)

// pageLimit приводит запрошенный размер страницы к допустимому: 0 — по
// умолчанию, больше максимума — максимум.
func pageLimit(limit int) int {
	switch {
	case limit <= 0:
		return DefaultPageLimit
	case limit > MaxPageLimit:
		return MaxPageLimit
	}
	return limit
}

// cursor — содержимое непрозрачного курсора. Kind отличает курсоры разных
// списков, чтобы курсор пользователей не приняли за курсор инвайтов.
type cursor struct {
	Kind string `json:"k"`
	Name string `json:"n,omitempty"`
	ID   int64  `json:"i"`
}

const (
	cursorUsers   = "u"
	cursorInvites = "i"
)

// encodeCursor упаковывает позицию в строку base64url.
func encodeCursor(c cursor) string {
	raw, err := json.Marshal(c)
	if err != nil {
		// Структура из строк и чисел сериализуется всегда.
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// decodeCursor разбирает курсор ожидаемого вида; пустая строка — начало списка
// (ok = false). Испорченный курсор — ErrInvalidCursor.
func decodeCursor(s, kind string) (c cursor, ok bool, err error) {
	if s == "" {
		return cursor{}, false, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return cursor{}, false, ErrInvalidCursor
	}
	if err := json.Unmarshal(raw, &c); err != nil || c.Kind != kind || c.ID <= 0 {
		return cursor{}, false, ErrInvalidCursor
	}
	return c, true, nil
}
