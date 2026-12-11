// Package converter — мапперы domain → dto для WebSocket. Общие с REST модели
// (сообщение, чат, сводка звонка, участник, гостевая ссылка) переводит
// transport/http/converter; здесь — только то, что есть лишь в протоколе WS:
// состояние комнаты, чат звонка, вызов, завершение, ready, коды ошибок.
package converter

import (
	"errors"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	httpconv "github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	httpdto "github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// CallState — полное состояние комнаты для участника self. Гостю гостевая
// ссылка не показывается; publicURL нужен для её полного адреса.
func CallState(r *call.Room, self call.PeerID, forGuest bool, publicURL string) dto.CallState {
	out := dto.CallState{
		CallID:     dto.UUID(r.ID),
		ChatID:     r.ChatID,
		Kind:       httpconv.CallKind(r.Kind),
		State:      dto.CallStateActive,
		StartedAt:  r.ConversationStart(),
		Capacity:   call.Capacity,
		SelfPeerID: string(self),
		Peers:      httpconv.CallPeers(r.Peers),
		Chat:       CallChatMessages(r.Chat.Items()),
	}
	if r.State == call.StateRinging {
		out.State = dto.CallStateRinging
	}
	if r.Title != "" {
		title := r.Title
		out.Title = &title
	}
	if r.ScreenPeerID != "" {
		id := string(r.ScreenPeerID)
		out.ScreenPeerID = &id
	}
	if r.GuestLink != nil && !forGuest {
		link := httpconv.GuestLink(*r.GuestLink, publicURL)
		out.GuestLink = &link
	}
	return out
}

// CallChatMessage — сообщение чата звонка.
func CallChatMessage(m call.ChatMessage) dto.CallChatMessage {
	out := dto.CallChatMessage{
		ID:      m.ID,
		PeerID:  string(m.PeerID),
		Name:    m.Name,
		IsGuest: m.IsGuest,
		Kind:    string(call.ChatText),
		SentAt:  m.SentAt,
	}
	if m.Kind == call.ChatSystem {
		out.Kind = string(call.ChatSystem)
		ev := string(m.Event)
		out.Event = &ev
		return out
	}
	text := m.Text
	out.Text = &text
	return out
}

// CallChatMessages переводит ленту чата звонка; всегда не nil.
func CallChatMessages(ms []call.ChatMessage) []dto.CallChatMessage {
	out := make([]dto.CallChatMessage, 0, len(ms))
	for _, m := range ms {
		out = append(out, CallChatMessage(m))
	}
	return out
}

// CallRing — входящий вызов от from; истекает через call.RingTimeout после startedAt.
func CallRing(r *call.Room, from user.User) dto.CallRingPayload {
	return dto.CallRingPayload{
		CallID:    dto.UUID(r.ID),
		ChatID:    r.ChatID,
		From:      httpconv.User(from),
		ExpiresAt: r.StartedAt.Add(call.RingTimeout),
	}
}

// CallEnded — завершение звонка для получателя. Длительность — только если
// разговор был (комната в active).
func CallEnded(r *call.Room, reason call.EndReason, now time.Time) dto.CallEndedPayload {
	out := dto.CallEndedPayload{
		CallID: dto.UUID(r.ID),
		ChatID: r.ChatID,
		Reason: dto.CallEndReason(reason),
	}
	if r.State == call.StateActive {
		sec := int(r.Duration(now) / time.Second)
		out.DurationSec = &sec
	}
	return out
}

// CallSummary — call.summary; s = nil — звонок в чате закончился.
func CallSummary(chatID int64, s *call.Summary) dto.CallSummaryPayload {
	out := dto.CallSummaryPayload{ChatID: chatID}
	if s != nil {
		summary := httpconv.CallSummary(*s)
		out.Call = &summary
	}
	return out
}

// CallPeerLeft — call.peer.left.
func CallPeerLeft(callID call.ID, peerID call.PeerID, reason call.LeftReason) dto.CallPeerLeftPayload {
	return dto.CallPeerLeftPayload{CallID: dto.UUID(callID), PeerID: string(peerID), Reason: dto.PeerLeftReason(reason)}
}

// CallScreen — call.screen; пустой peerID — показ закончился.
func CallScreen(callID call.ID, peerID call.PeerID) dto.CallScreenPayload {
	out := dto.CallScreenPayload{CallID: dto.UUID(callID)}
	if peerID != "" {
		id := string(peerID)
		out.PeerID = &id
	}
	return out
}

// ReadyForUser — ready пользователя: идущие звонки в его чатах и звонящие ему вызовы.
func ReadyForUser(userID int64, now time.Time, calls []call.Summary, ringing []dto.CallRingPayload) dto.ReadyPayload {
	id := userID
	summaries := make([]httpdto.CallSummary, 0, len(calls))
	for _, s := range calls {
		summaries = append(summaries, httpconv.CallSummary(s))
	}
	if ringing == nil {
		ringing = []dto.CallRingPayload{}
	}
	return dto.ReadyPayload{UserID: &id, ServerTime: now, Calls: summaries, Ringing: ringing}
}

// ReadyForGuest — ready гостя: его место и его звонок.
func ReadyForGuest(peer call.Peer, now time.Time, summary call.Summary) dto.ReadyPayload {
	p := httpconv.CallPeer(peer)
	return dto.ReadyPayload{
		Peer:       &p,
		ServerTime: now,
		Calls:      []httpdto.CallSummary{httpconv.CallSummary(summary)},
		Ringing:    []dto.CallRingPayload{},
	}
}

// ErrorCode переводит доменную ошибку звонка в код ошибки протокола.
func ErrorCode(err error) dto.ErrorCode {
	switch {
	case errors.Is(err, call.ErrRoomFull):
		return dto.ErrRoomFull
	case errors.Is(err, call.ErrScreenBusy):
		return dto.ErrScreenBusy
	case errors.Is(err, call.ErrGuestScreen):
		return dto.ErrForbidden
	case errors.Is(err, call.ErrNotInCall):
		return dto.ErrNotInCall
	}
	return dto.ErrInternal
}
