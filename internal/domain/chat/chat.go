package chat

import (
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// Type — вид чата.
type Type string

const (
	TypeDirect Type = "direct"
	TypeGroup  Type = "group"
)

// Chat — чат, как он хранится.
type Chat struct {
	ID   int64
	Type Type
	// Title — название группы; у личного чата пустое.
	Title string
	// OwnerID — владелец группы; у личного чата — кто его создал.
	OwnerID int64
	// DirectUserLo < DirectUserHi — пара личного чата; у группы нули.
	DirectUserLo int64
	DirectUserHi int64
	// LastMessageID — 0, если сообщений нет.
	LastMessageID int64
	CreatedAt     time.Time
}

// IsGroup сообщает, что чат — группа.
func (c Chat) IsGroup() bool { return c.Type == TypeGroup }

// IsOwner сообщает, что пользователь — владелец чата.
func (c Chat) IsOwner(userID int64) bool { return c.OwnerID == userID }

// PeerOf возвращает собеседника в личном чате (0 — не личный чат или
// пользователь в нём не участвует).
func (c Chat) PeerOf(userID int64) int64 {
	if c.Type != TypeDirect {
		return 0
	}
	switch userID {
	case c.DirectUserLo:
		return c.DirectUserHi
	case c.DirectUserHi:
		return c.DirectUserLo
	}
	return 0
}

// VisibleTo сообщает, виден ли чат участнику в списке: пустой личный чат виден
// только создавшему, собеседнику — после первого сообщения.
func (c Chat) VisibleTo(userID int64) bool {
	return c.Type == TypeGroup || c.LastMessageID != 0 || c.OwnerID == userID
}

// Member — участие пользователя в чате.
type Member struct {
	ChatID            int64
	UserID            int64
	JoinedAt          time.Time
	LastReadMessageID int64
}

// MemberProfile — участник с профилем, для списка участников.
type MemberProfile struct {
	User     user.User
	IsOwner  bool
	JoinedAt time.Time
}

// View — чат глазами конкретного пользователя (ответ API и события chat.*).
// Сводка звонка в View не входит: она живёт в памяти (domain/call) и
// добавляется транспортом.
type View struct {
	Chat Chat
	// Peer — собеседник в личном чате; у группы nil.
	Peer        *user.User
	MemberCount int
	// LastMessage — nil, если сообщений нет.
	LastMessage *Message
	// UnreadCount — чужие сообщения с id > MyLastReadMessageID.
	UnreadCount         int
	MyLastReadMessageID int64
	// OthersLastReadMessageID — максимум указателей остальных участников.
	OthersLastReadMessageID int64
}
