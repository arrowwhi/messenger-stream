package dto

import (
	"encoding/json"
	"time"

	httpdto "github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// ---------- сервер → клиент ----------

// ReadyPayload — ready. У пользователя UserID задан, Peer = nil; у гостя наоборот.
type ReadyPayload struct {
	UserID     *int64                `json:"user_id"`
	Peer       *httpdto.CallPeer     `json:"peer"`
	ServerTime time.Time             `json:"server_time"`
	Calls      []httpdto.CallSummary `json:"calls"`
	Ringing    []CallRingPayload     `json:"ringing"`
}

// MessageNewPayload — message.new.
type MessageNewPayload struct {
	Message httpdto.Message `json:"message"`
}

// MessageReactionPayload — message.reaction (та же форма, что ответ REST).
type MessageReactionPayload = httpdto.MessageReactions

// ChatReadPayload — chat.read.
type ChatReadPayload struct {
	ChatID            int64 `json:"chat_id"`
	UserID            int64 `json:"user_id"`
	LastReadMessageID int64 `json:"last_read_message_id"`
}

// ChatTypingPayload — chat.typing.
type ChatTypingPayload struct {
	ChatID int64 `json:"chat_id"`
	UserID int64 `json:"user_id"`
}

// PresenceUser — статус одного пользователя: элемент presence.snapshot и
// нагрузка presence.changed. LastSeenAt = nil — в сети или ни разу не заходил.
type PresenceUser struct {
	UserID     int64      `json:"user_id"`
	Online     bool       `json:"online"`
	LastSeenAt *time.Time `json:"last_seen_at"`
}

// PresenceSnapshotPayload — presence.snapshot; Users всегда не nil.
type PresenceSnapshotPayload struct {
	Users []PresenceUser `json:"users"`
}

// ChatPayload — chat.created и chat.updated.
type ChatPayload struct {
	Chat httpdto.Chat `json:"chat"`
}

// ChatRemovedPayload — chat.removed.
type ChatRemovedPayload struct {
	ChatID int64 `json:"chat_id"`
}

// CallSummaryPayload — call.summary; Call = nil — звонок закончился.
type CallSummaryPayload struct {
	ChatID int64                `json:"chat_id"`
	Call   *httpdto.CallSummary `json:"call"`
}

// CallRingPayload — call.ring и элемент ready.ringing.
type CallRingPayload struct {
	CallID    UUID         `json:"call_id"`
	ChatID    int64        `json:"chat_id"`
	From      httpdto.User `json:"from"`
	ExpiresAt time.Time    `json:"expires_at"`
}

// CallState — call.state: полное состояние комнаты для участника.
type CallState struct {
	CallID       UUID               `json:"call_id"`
	ChatID       int64              `json:"chat_id"`
	Kind         httpdto.CallKind   `json:"kind"`
	State        string             `json:"state"`
	Title        *string            `json:"title"`
	StartedAt    time.Time          `json:"started_at"`
	Capacity     int                `json:"capacity"`
	SelfPeerID   string             `json:"self_peer_id"`
	Peers        []httpdto.CallPeer `json:"peers"`
	ScreenPeerID *string            `json:"screen_peer_id"`
	GuestLink    *httpdto.GuestLink `json:"guest_link"`
	Chat         []CallChatMessage  `json:"chat"`
}

// Состояния комнаты в CallState.State.
const (
	CallStateRinging = "ringing"
	CallStateActive  = "active"
)

// CallChatMessage — сообщение временного чата звонка.
type CallChatMessage struct {
	ID      int64  `json:"id"`
	PeerID  string `json:"peer_id"`
	Name    string `json:"name"`
	IsGuest bool   `json:"is_guest"`
	// Kind — text или system.
	Kind string `json:"kind"`
	// Event — joined/left у системных, nil у текстовых.
	Event *string `json:"event"`
	// Text — у текстовых, nil у системных.
	Text   *string   `json:"text"`
	SentAt time.Time `json:"sent_at"`
}

// CallPeerPayload — call.peer.joined и call.peer.updated.
type CallPeerPayload struct {
	CallID UUID             `json:"call_id"`
	Peer   httpdto.CallPeer `json:"peer"`
}

// CallPeerLeftPayload — call.peer.left.
type CallPeerLeftPayload struct {
	CallID UUID           `json:"call_id"`
	PeerID string         `json:"peer_id"`
	Reason PeerLeftReason `json:"reason"`
}

// CallScreenPayload — call.screen; PeerID = nil — показ закончился.
type CallScreenPayload struct {
	CallID UUID    `json:"call_id"`
	PeerID *string `json:"peer_id"`
}

// CallSignalPayload — call.signal от сервера адресату. Data пересылается как есть.
type CallSignalPayload struct {
	CallID     UUID            `json:"call_id"`
	FromPeerID string          `json:"from_peer_id"`
	Kind       SignalKind      `json:"kind"`
	Data       json.RawMessage `json:"data"`
}

// CallChatPayload — call.chat.
type CallChatPayload struct {
	CallID  UUID            `json:"call_id"`
	Message CallChatMessage `json:"message"`
}

// CallGuestLinkPayload — call.guest_link; Link = nil — ссылку отозвали.
type CallGuestLinkPayload struct {
	CallID UUID               `json:"call_id"`
	Link   *httpdto.GuestLink `json:"link"`
}

// CallEndedPayload — call.ended. DurationSec — только если звонок был active.
type CallEndedPayload struct {
	CallID      UUID          `json:"call_id"`
	ChatID      int64         `json:"chat_id"`
	Reason      CallEndReason `json:"reason"`
	DurationSec *int          `json:"duration_sec,omitempty"`
}

// AckPayload — ack. CallID — для call.invite и call.join.
type AckPayload struct {
	ID     string `json:"id"`
	CallID *UUID  `json:"call_id,omitempty"`
}

// ErrorPayload — error. ID — если команда его содержала.
type ErrorPayload struct {
	ID      string    `json:"id,omitempty"`
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

// EmptyPayload — пустая нагрузка ping и pong.
type EmptyPayload struct{}

// ---------- клиент → сервер ----------

// ChatIDPayload — typing и call.invite.
type ChatIDPayload struct {
	ChatID int64 `json:"chat_id"`
}

// CallIDPayload — call.accept, call.decline, call.cancel, call.leave,
// call.screen.start, call.screen.stop.
type CallIDPayload struct {
	CallID UUID `json:"call_id"`
}

// CallJoinPayload — call.join: пользователь передаёт ChatID, гость — ничего.
type CallJoinPayload struct {
	ChatID *int64 `json:"chat_id,omitempty"`
}

// CallSignalCommandPayload — call.signal от клиента.
type CallSignalCommandPayload struct {
	CallID   UUID            `json:"call_id"`
	ToPeerID string          `json:"to_peer_id"`
	Kind     SignalKind      `json:"kind"`
	Data     json.RawMessage `json:"data"`
}

// CallMediaPayload — call.media.
type CallMediaPayload struct {
	CallID       UUID `json:"call_id"`
	Muted        bool `json:"muted"`
	MicAvailable bool `json:"mic_available"`
}

// CallChatSendPayload — call.chat.send.
type CallChatSendPayload struct {
	CallID   UUID   `json:"call_id"`
	ClientID UUID   `json:"client_id"`
	Text     string `json:"text"`
}

// GuestAuthPayload — guest.auth.
type GuestAuthPayload struct {
	GuestToken string `json:"guest_token"`
}
