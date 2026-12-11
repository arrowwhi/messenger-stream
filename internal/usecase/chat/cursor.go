package chat

import (
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

// Размер страницы списка чатов (Limit в контракте).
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

// listCursor — содержимое непрозрачного курсора списка чатов. Kind отличает
// его от курсоров других списков; время — с наносекундами (RFC 3339), чтобы
// не округлить created_at из базы.
type listCursor struct {
	Kind          string    `json:"k"`
	LastMessageID int64     `json:"m"`
	CreatedAt     time.Time `json:"t"`
	ChatID        int64     `json:"i"`
}

const cursorChats = "c"

// encodeListCursor упаковывает позицию в строку base64url; nil — пустая строка.
func encodeListCursor(c *chat.ListCursor) string {
	if c == nil {
		return ""
	}
	raw, err := json.Marshal(listCursor{Kind: cursorChats, LastMessageID: c.LastMessageID, CreatedAt: c.CreatedAt, ChatID: c.ChatID})
	if err != nil {
		// Структура из чисел и времени сериализуется всегда.
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// decodeListCursor разбирает курсор; пустая строка — начало списка (nil).
// Испорченный курсор — ErrInvalidCursor.
func decodeListCursor(s string) (*chat.ListCursor, error) {
	if s == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, ErrInvalidCursor
	}
	var c listCursor
	if err := json.Unmarshal(raw, &c); err != nil || c.Kind != cursorChats || c.ChatID <= 0 || c.LastMessageID < 0 || c.CreatedAt.IsZero() {
		return nil, ErrInvalidCursor
	}
	return &chat.ListCursor{LastMessageID: c.LastMessageID, CreatedAt: c.CreatedAt, ChatID: c.ChatID}, nil
}
