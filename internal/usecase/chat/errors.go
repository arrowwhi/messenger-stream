package chat

import "errors"

// Ошибки сценариев переписки сверх ошибок хранилища (domain/chat/errors.go).
var (
	// ErrForbidden — действие доступно только владельцу группы (403 forbidden).
	ErrForbidden = errors.New("only the group owner can do this")
	// ErrMessageIsSystem — реакция на системное сообщение (422 message_is_system).
	ErrMessageIsSystem = errors.New("system messages take no reactions")
	// ErrInvalidCursor — курсор списка чатов испорчен (400 bad_request).
	ErrInvalidCursor = errors.New("invalid cursor")
	// ErrCursorConflict — в истории задано больше одного курсора из before,
	// after, around (400 bad_request).
	ErrCursorConflict = errors.New("history cursors are mutually exclusive")
)
