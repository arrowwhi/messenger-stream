package chat

import (
	"fmt"
	"time"
)

// MessageKind — вид сообщения.
type MessageKind string

const (
	KindText   MessageKind = "text"
	KindSystem MessageKind = "system"
)

// ClientID — UUID, который клиент присваивает сообщению до отправки
// (идемпотентность). Нулевое значение — «нет».
type ClientID [16]byte

// IsZero сообщает, что идентификатор не задан.
func (id ClientID) IsZero() bool { return id == ClientID{} }

// String возвращает каноническую запись UUID.
func (id ClientID) String() string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

// Message — сообщение чата.
type Message struct {
	ID       int64
	ChatID   int64
	AuthorID int64
	Kind     MessageKind
	// Text — у текстового сообщения; у системного пустой.
	Text string
	// ReplyToID — на какое сообщение ответ (0 — не ответ); ReplyTo — его цитата
	// для чтения (nil, если не ответ или исходное недоступно).
	ReplyToID int64
	ReplyTo   *Quote
	// System — содержимое системного сообщения; у текстового nil.
	System *SystemEvent
	// Reactions — реакции по видам, в порядке первой постановки.
	Reactions []ReactionGroup
	ClientID  ClientID
	CreatedAt time.Time
}

// Quote — цитата сообщения, на которое ответили.
type Quote struct {
	MessageID int64
	AuthorID  int64
	Text      string
}

// SystemEventType — вид системного сообщения.
type SystemEventType string

const (
	EventGroupCreated  SystemEventType = "group_created"
	EventMembersAdded  SystemEventType = "members_added"
	EventMemberRemoved SystemEventType = "member_removed"
	EventMemberLeft    SystemEventType = "member_left"
	EventGroupRenamed  SystemEventType = "group_renamed"
	EventOwnerChanged  SystemEventType = "owner_changed"
	EventCallEnded     SystemEventType = "call_ended"
	EventCallMissed    SystemEventType = "call_missed"
)

// MissedReason — почему личный вызов не состоялся.
type MissedReason string

const (
	MissedNoAnswer  MissedReason = "no_answer"
	MissedDeclined  MissedReason = "declined"
	MissedCancelled MissedReason = "cancelled"
	MissedBusy      MissedReason = "busy"
)

// SystemEvent — содержимое системного сообщения. Действующее лицо — автор
// сообщения. Заполнены только поля, относящиеся к Type:
//
//	members_added  — UserIDs
//	member_removed — UserID (кого удалили)
//	group_renamed  — Title
//	owner_changed  — UserID (новый владелец)
//	call_ended     — DurationSec
//	call_missed    — MissedReason
type SystemEvent struct {
	Type         SystemEventType
	UserIDs      []int64
	UserID       int64
	Title        string
	DurationSec  int
	MissedReason MissedReason
}
