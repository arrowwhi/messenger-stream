package chat

import "errors"

// Ошибки хранилища переписки. Репозитории возвращают их вместо ошибок
// драйвера; транспорт переводит их в коды ответа контракта.
var (
	// ErrChatNotFound — чата нет или пользователь в нём не участвует (для
	// чтения чужой чат неотличим от несуществующего).
	ErrChatNotFound = errors.New("chat not found")
	// ErrNotMember — пользователь не участник чата.
	ErrNotMember = errors.New("not a chat member")
	// ErrUserNotFound — пользователя нет.
	ErrUserNotFound = errors.New("user not found")
	// ErrMessageNotFound — сообщения нет или оно из другого чата.
	ErrMessageNotFound = errors.New("message not found")
	// ErrReplyNotFound — сообщение, на которое отвечают, не текстовое
	// сообщение этого чата.
	ErrReplyNotFound = errors.New("reply target not found")
	// ErrIdempotencyConflict — client_id уже использован этим автором в
	// другом чате.
	ErrIdempotencyConflict = errors.New("client_id already used in another chat")
	// ErrOwnerMustTransfer — владелец не может покинуть группу, в которой есть
	// другие участники, не передав её.
	ErrOwnerMustTransfer = errors.New("owner must transfer the group first")
	// ErrGroupOnly — операция допустима только для группы.
	ErrGroupOnly = errors.New("operation is allowed for groups only")
)
