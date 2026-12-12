// Package dto — кадры протокола WebSocket: конверт {type, payload, id?} и
// полезные нагрузки событий и команд. Контракт — api/ws/protocol.yaml (JSON
// Schema), каналы — api/asyncapi.yaml, проза — api/PROTOCOL.md.
//
// Пакет написан руками; соответствие схеме проверяет контрактный тест
// (contract_test.go): образец каждого кадра сериализуется и валидируется по
// своей definition из protocol.yaml. Общие с REST модели (Message, Chat,
// CallSummary, CallPeer, GuestLink, User, MessageReactions) берутся из
// сгенерированного transport/http/dto — их форма задаётся одними и теми же
// файлами api/schemas/*.yaml. CallState и CallChatMessage в REST не
// используются, поэтому описаны здесь.
package dto

import (
	"encoding/json"
	"fmt"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
)

// Type — тип кадра.
type Type string

// Сервер → клиент.
const (
	TypeReady           Type = "ready"
	TypeMessageNew      Type = "message.new"
	TypeMessageReaction Type = "message.reaction"
	TypeChatRead        Type = "chat.read"
	TypeChatTyping      Type = "chat.typing"
	TypeChatCreated     Type = "chat.created"
	TypeChatUpdated     Type = "chat.updated"
	TypeChatRemoved     Type = "chat.removed"
	TypeCallSummary     Type = "call.summary"
	TypeCallRing        Type = "call.ring"
	TypeCallState       Type = "call.state"
	TypeCallPeerJoined  Type = "call.peer.joined"
	TypeCallPeerUpdated Type = "call.peer.updated"
	TypeCallPeerLeft    Type = "call.peer.left"
	TypeCallScreen      Type = "call.screen"
	TypeCallSignal      Type = "call.signal"
	TypeCallChat        Type = "call.chat"
	TypeCallGuestLink   Type = "call.guest_link"
	TypeCallEnded       Type = "call.ended"
	TypeAck             Type = "ack"
	TypeError           Type = "error"
	TypePong            Type = "pong"
)

// Сервер → клиент: присутствие (api/PROTOCOL.md, раздел 3.1).
const (
	TypePresenceSnapshot Type = "presence.snapshot"
	TypePresenceChanged  Type = "presence.changed"
)

// Клиент → сервер. call.signal — тот же тип, что у события, но с другой нагрузкой.
const (
	TypePing            Type = "ping"
	TypeTyping          Type = "typing"
	TypeCallInvite      Type = "call.invite"
	TypeCallAccept      Type = "call.accept"
	TypeCallDecline     Type = "call.decline"
	TypeCallCancel      Type = "call.cancel"
	TypeCallJoin        Type = "call.join"
	TypeCallLeave       Type = "call.leave"
	TypeCallSignalSend  Type = "call.signal"
	TypeCallMedia       Type = "call.media"
	TypeCallScreenStart Type = "call.screen.start"
	TypeCallScreenStop  Type = "call.screen.stop"
	TypeCallChatSend    Type = "call.chat.send"
	TypeGuestAuth       Type = "guest.auth"
)

// ServerTypes — все типы кадров сервера; ClientTypes — команд клиента.
var (
	ServerTypes = []Type{
		TypeReady, TypeMessageNew, TypeMessageReaction, TypeChatRead, TypeChatTyping,
		TypeChatCreated, TypeChatUpdated, TypeChatRemoved, TypeCallSummary, TypeCallRing,
		TypeCallState, TypeCallPeerJoined, TypeCallPeerUpdated, TypeCallPeerLeft, TypeCallScreen,
		TypeCallSignal, TypeCallChat, TypeCallGuestLink, TypeCallEnded, TypeAck, TypeError, TypePong,
		TypePresenceSnapshot, TypePresenceChanged,
	}
	ClientTypes = []Type{
		TypePing, TypeTyping, TypeCallInvite, TypeCallAccept, TypeCallDecline, TypeCallCancel,
		TypeCallJoin, TypeCallLeave, TypeCallSignalSend, TypeCallMedia, TypeCallScreenStart,
		TypeCallScreenStop, TypeCallChatSend, TypeGuestAuth,
	}
)

// Коды закрытия соединения.
const (
	CloseUnauthorized = 4401 // нет сессии, неверный токен гостя
	CloseAuthTimeout  = 4408 // гость не прислал guest.auth за AuthTimeout
	CloseReplaced     = 4409 // вытеснен другим соединением (гость с тем же токеном)
	CloseRateLimited  = 4429 // слишком много команд
)

// Тайминги соединения.
const (
	PingInterval = 25 * time.Second // клиент шлёт ping
	IdleTimeout  = 60 * time.Second // сервер закрывает после тишины
	AuthTimeout  = 5 * time.Second  // гость должен прислать guest.auth
	TypingTTL    = 5 * time.Second  // «печатает» гаснет на клиенте
	TypingEvery  = 3 * time.Second  // клиент шлёт typing не чаще
)

// Envelope — кадр. ID — только у команд клиента (вернётся в ack/error).
type Envelope struct {
	Type    Type            `json:"type"`
	ID      string          `json:"id,omitempty"`
	Payload json.RawMessage `json:"payload"`
}

// Encode собирает кадр сервера с полезной нагрузкой payload.
func Encode(t Type, payload any) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode %s payload: %w", t, err)
	}
	return json.Marshal(Envelope{Type: t, Payload: raw})
}

// Decode разбирает конверт; полезную нагрузку разбирает обработчик по Type.
func Decode(data []byte) (Envelope, error) {
	var e Envelope
	if err := json.Unmarshal(data, &e); err != nil {
		return Envelope{}, fmt.Errorf("decode envelope: %w", err)
	}
	if e.Type == "" {
		return Envelope{}, fmt.Errorf("decode envelope: empty type")
	}
	return e, nil
}

// UUID — идентификатор звонка и client_id в JSON.
type UUID = openapi_types.UUID

// ErrorCode — код ошибки команды.
type ErrorCode string

const (
	ErrBadRequest   ErrorCode = "bad_request"
	ErrUnauthorized ErrorCode = "unauthorized"
	ErrForbidden    ErrorCode = "forbidden"
	ErrNotFound     ErrorCode = "not_found"
	ErrRoomFull     ErrorCode = "room_full"
	ErrNotInCall    ErrorCode = "not_in_call"
	ErrScreenBusy   ErrorCode = "screen_busy"
	ErrBusy         ErrorCode = "busy"
	ErrCallEnded    ErrorCode = "call_ended"
	ErrRateLimited  ErrorCode = "rate_limited"
	ErrInternal     ErrorCode = "internal"
)

// SignalKind — вид сигнала WebRTC.
type SignalKind string

const (
	SignalDescription SignalKind = "description"
	SignalCandidate   SignalKind = "candidate"
)

// CallEndReason — почему звонок закончился для получателя.
type CallEndReason string

const (
	EndDeclined          CallEndReason = "declined"
	EndNoAnswer          CallEndReason = "no_answer"
	EndBusy              CallEndReason = "busy"
	EndCancelled         CallEndReason = "cancelled"
	EndHangup            CallEndReason = "hangup"
	EndEnded             CallEndReason = "ended"
	EndAnsweredElsewhere CallEndReason = "answered_elsewhere"
	EndDeclinedElsewhere CallEndReason = "declined_elsewhere"
)

// PeerLeftReason — почему участник покинул комнату.
type PeerLeftReason string

const (
	LeftByUser   PeerLeftReason = "left"
	LeftLost     PeerLeftReason = "lost"
	LeftReplaced PeerLeftReason = "replaced"
)
