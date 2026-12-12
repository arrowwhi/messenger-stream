package call

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

// Константы комнаты (api/PROTOCOL.md).
const (
	// Capacity — мест в комнате вместе с гостями (потолок mesh).
	Capacity = 5
	// RingTimeout — сколько звонит личный вызов до no_answer.
	RingTimeout = 45 * time.Second
	// ReconnectGrace — сколько держится место оборвавшегося участника.
	ReconnectGrace = 30 * time.Second
	// ChatHistorySize — сколько последних сообщений чата звонка хранится.
	ChatHistorySize = 200
	// ChatTextMaxLen — длина сообщения чата звонка в символах.
	ChatTextMaxLen = 1000
	// GuestNameMaxLen — длина имени гостя в символах.
	GuestNameMaxLen = 32
	// MaxSignalBytes — предел кадра call.signal.
	MaxSignalBytes = 64 << 10
)

// Ошибки правил комнаты.
var (
	ErrRoomFull    = errors.New("room is full")
	ErrScreenBusy  = errors.New("screen is already shared by another peer")
	ErrGuestScreen = errors.New("guests cannot share screen")
	ErrNotInCall   = errors.New("peer is not in the call")
	// ErrCallNotFound — комнаты нет (звонок закончился или не начинался).
	ErrCallNotFound = errors.New("call not found")
	// ErrChatForbidden — чат звонка недоступен (в личном звонке его нет).
	ErrChatForbidden = errors.New("call chat is not available")
	// ErrCallNotActive — разговор ещё не начался (неотвеченный личный вызов):
	// войти в такую комнату обычным входом нельзя.
	ErrCallNotActive = errors.New("call is not active")
	// ErrPeerNotFound — адресата call.signal нет в комнате отправителя.
	ErrPeerNotFound = errors.New("peer not found in the call")
	// ErrUnavailable — звонки недоступны: сервер останавливается.
	ErrUnavailable = errors.New("calls are unavailable: server is shutting down")
	// ErrPeerOverloaded — очередь адресата call.signal близка к пределу:
	// сигнал не поставлен, отправителю стоит повторить позже.
	ErrPeerOverloaded = errors.New("peer is overloaded")
	// ErrBusy — вызов не начат: у звонящего уже есть неотвеченный вызов
	// (входящий или исходящий) или в этом чате уже идёт вызов или звонок.
	ErrBusy = errors.New("caller is busy")
	// ErrCallEnded — неотвеченного вызова больше нет: его уже приняли,
	// отклонили, отменили или он истёк.
	ErrCallEnded = errors.New("call has already ended")
	// ErrNotDirect — вызов (call.invite) бывает только в личном чате.
	ErrNotDirect = errors.New("call invite is available only in a direct chat")
	// ErrNotCallee — принять или отклонить вызов может только вызываемый.
	ErrNotCallee = errors.New("only the callee can answer the call")
)

// ID — идентификатор звонка (UUID).
type ID [16]byte

// String возвращает каноническую запись UUID.
func (id ID) String() string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

// Kind — вид звонка.
type Kind string

const (
	KindDirect Kind = "direct"
	KindGroup  Kind = "group"
)

// State — состояние комнаты.
type State string

const (
	// StateRinging — личный вызов ещё не принят.
	StateRinging State = "ringing"
	// StateActive — разговор идёт.
	StateActive State = "active"
)

// EndReason — почему звонок или вызов закончился для получателя call.ended.
type EndReason string

const (
	EndDeclined          EndReason = "declined"
	EndNoAnswer          EndReason = "no_answer"
	EndBusy              EndReason = "busy"
	EndCancelled         EndReason = "cancelled"
	EndHangup            EndReason = "hangup"
	EndEnded             EndReason = "ended"
	EndAnsweredElsewhere EndReason = "answered_elsewhere"
	EndDeclinedElsewhere EndReason = "declined_elsewhere"
)

// LeftReason — почему участник покинул комнату.
type LeftReason string

const (
	LeftByUser   LeftReason = "left"
	LeftLost     LeftReason = "lost"
	LeftReplaced LeftReason = "replaced"
)

// PeerID — идентификатор места в комнате; новый при каждом входе.
type PeerID string

// Polite сообщает, «вежлив» ли a в паре с b (perfect negotiation): вежлив
// участник с лексикографически большим peer_id.
func Polite(a, b PeerID) bool { return a > b }

// ConnID — идентификатор соединения WebSocket, которое занимает место
// (присваивает транспорт; уникален в пределах процесса).
type ConnID string

// Peer — занятое место в комнате.
type Peer struct {
	ID PeerID
	// ConnID — соединение, занимающее место; пусто, пока место удерживается
	// после обрыва (Reconnecting).
	ConnID ConnID
	// UserID — пользователь; у гостя 0.
	UserID       int64
	IsGuest      bool
	Name         string
	Muted        bool
	MicAvailable bool
	Reconnecting bool
	JoinedAt     time.Time
	// LostAt — момент обрыва соединения; нулевой — участник на связи.
	LostAt time.Time
}

// GuestLink — гостевая ссылка комнаты (одна на комнату).
type GuestLink struct {
	Token     string
	CallID    ID
	CreatedBy int64
	CreatedAt time.Time
}

// GuestSession — сессия гостя на один звонок: действует, пока идёт звонок.
// Сам токен — у гостя; здесь его SHA-256.
type GuestSession struct {
	TokenHash [32]byte
	PeerID    PeerID
	Name      string
	CallID    ID
	CreatedAt time.Time
}

// NormalizeGuestName обрезает крайние пробелы в имени гостя.
func NormalizeGuestName(name string) string { return strings.TrimSpace(name) }

// ValidateGuestName проверяет нормализованное имя гостя: 1–32 символа.
func ValidateGuestName(name string) error { return field.Length(name, 1, GuestNameMaxLen) }

// ValidateChatText проверяет текст сообщения чата звонка: 1–1000 символов
// после обрезки крайних пробелов.
func ValidateChatText(text string) error {
	return field.Length(strings.TrimSpace(text), 1, ChatTextMaxLen)
}

// Participant — краткие сведения об участнике для сводки.
type Participant struct {
	PeerID  PeerID
	UserID  int64
	Name    string
	IsGuest bool
}

// Summary — сводка звонка для участников чата (плашка «идёт звонок»).
type Summary struct {
	CallID       ID
	ChatID       int64
	Kind         Kind
	Participants []Participant
	// StartedAt — начало разговора (Room.ConversationStart).
	StartedAt time.Time
}

// Count — занятые места.
func (s Summary) Count() int { return len(s.Participants) }
