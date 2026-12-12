// Package converter — мапперы domain → dto для WebSocket. Общие с REST модели
// (сообщение, чат, сводка звонка, участник, гостевая ссылка) переводит
// transport/http/converter; здесь — то, что есть лишь в протоколе WS:
// доменные события в кадры (Event: события чатов message.new,
// message.reaction, chat.read, chat.created, chat.updated, chat.removed,
// звонков call.state, call.peer.*, call.screen, call.chat, call.signal,
// call.summary, call.ring, call.ended, call.guest_link и присутствия
// presence.changed, presence.snapshot), состояние комнаты, чат звонка, вызов,
// завершение, ready, коды ошибок.
package converter

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/presence"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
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

// Ring — call.ring и элемент ready.ringing по событию начала вызова.
func Ring(ev call.RingStarted) dto.CallRingPayload {
	return dto.CallRingPayload{
		CallID:    dto.UUID(ev.CallID),
		ChatID:    ev.ChatID,
		From:      httpconv.User(ev.From),
		ExpiresAt: ev.ExpiresAt,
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

// ErrBadRequest — команда не по схеме: кривая нагрузка, лишние поля, неверные
// значения. Обработчики команд оборачивают её (ws.DecodePayload делает это
// сам), ErrorCode переводит в bad_request.
var ErrBadRequest = errors.New("bad request")

// ErrUnknownEvent — у события нет кадра в протоколе (нет ветки в Event).
var ErrUnknownEvent = errors.New("unknown realtime event")

// Event переводит доменное событие в тип и нагрузку кадра без адреса
// сервиса (Events{}.Event): ссылка гостя в call.state — относительная.
func Event(e realtime.Event) (dto.Type, any, error) { return Events{}.Event(e) }

// Events — перевод событий в кадры с настройками сервиса. PublicURL —
// PUBLIC_URL для полного адреса гостевой ссылки в call.state.
type Events struct {
	PublicURL string
}

// Event переводит доменное событие в тип и нагрузку кадра. Ветки добавляют
// задачи, объявляющие события (чат, звонки); событие без ветки —
// ErrUnknownEvent: хаб пишет его в лог и кадр не отправляет.
//
// События переписки (domain/chat/events.go): message.new одинаково для всех
// получателей (у нового сообщения нет реакций, mine не нужен);
// message.reaction, chat.created и chat.updated уже несут получателя
// (ViewerID) — для его mine и last_message. Сводка звонка в Chat событий —
// null (идущий звонок клиент узнаёт из call.summary и ready.calls).
//
// События звонков (domain/call/events.go, realtime.go): кому их слать,
// решает сигнализация (usecase call.Signaling); call.state уже вычислен для
// получателя (StateView: self, гостю — без ссылки).
func (c Events) Event(e realtime.Event) (dto.Type, any, error) {
	switch ev := e.(type) {
	case chat.MessageNew:
		msg, err := httpconv.Message(ev.Message, 0)
		if err != nil {
			return "", nil, err
		}
		return dto.TypeMessageNew, dto.MessageNewPayload{Message: msg}, nil
	case chat.MessageReaction:
		return dto.TypeMessageReaction, httpconv.MessageReactions(ev.ChatID, ev.MessageID, ev.Reactions, ev.ViewerID), nil
	case chat.ChatRead:
		return dto.TypeChatRead, dto.ChatReadPayload{
			ChatID: ev.ChatID, UserID: ev.UserID, LastReadMessageID: ev.LastReadMessageID,
		}, nil
	case chat.ChatCreated:
		v, err := httpconv.Chat(ev.View, nil, ev.ViewerID)
		if err != nil {
			return "", nil, err
		}
		return dto.TypeChatCreated, dto.ChatPayload{Chat: v}, nil
	case chat.ChatUpdated:
		v, err := httpconv.Chat(ev.View, nil, ev.ViewerID)
		if err != nil {
			return "", nil, err
		}
		return dto.TypeChatUpdated, dto.ChatPayload{Chat: v}, nil
	case chat.ChatRemoved:
		return dto.TypeChatRemoved, dto.ChatRemovedPayload{ChatID: ev.ChatID}, nil
	case call.StateView:
		return dto.TypeCallState, CallStateView(ev, c.PublicURL), nil
	case call.PeerJoined:
		return dto.TypeCallPeerJoined, dto.CallPeerPayload{CallID: dto.UUID(ev.CallID), Peer: httpconv.CallPeer(ev.Peer)}, nil
	case call.PeerUpdated:
		return dto.TypeCallPeerUpdated, dto.CallPeerPayload{CallID: dto.UUID(ev.CallID), Peer: httpconv.CallPeer(ev.Peer)}, nil
	case call.PeerLeft:
		return dto.TypeCallPeerLeft, CallPeerLeft(ev.CallID, ev.Peer.ID, ev.Reason), nil
	case call.ScreenChanged:
		return dto.TypeCallScreen, CallScreen(ev.CallID, ev.PeerID), nil
	case call.ChatMessageAdded:
		return dto.TypeCallChat, dto.CallChatPayload{CallID: dto.UUID(ev.CallID), Message: CallChatMessage(ev.Message)}, nil
	case call.CallEnded:
		return dto.TypeCallEnded, CallEndedEvent(ev), nil
	case call.RingStarted:
		return dto.TypeCallRing, Ring(ev), nil
	case call.SummaryChanged:
		return dto.TypeCallSummary, CallSummary(ev.ChatID, ev.Summary), nil
	case call.Signal:
		return dto.TypeCallSignal, CallSignal(ev), nil
	case call.GuestLinkChanged:
		return dto.TypeCallGuestLink, CallGuestLink(ev), nil
	case presence.Changed:
		return dto.TypePresenceChanged, PresenceUser(ev.Status), nil
	case presence.Snapshot:
		return dto.TypePresenceSnapshot, PresenceSnapshot(ev.Users), nil
	case nil:
		return "", nil, fmt.Errorf("%w: nil", ErrUnknownEvent)
	default:
		return "", nil, fmt.Errorf("%w: %T", ErrUnknownEvent, e)
	}
}

// CallStateView — call.state по снимку комнаты глазами получателя v.Self.
// Гостю гостевая ссылка не показывается; publicURL — для её полного адреса.
func CallStateView(v call.StateView, publicURL string) dto.CallState {
	r := v.Room
	out := dto.CallState{
		CallID:     dto.UUID(r.ID),
		ChatID:     r.ChatID,
		Kind:       httpconv.CallKind(r.Kind),
		State:      dto.CallStateActive,
		StartedAt:  r.StartedAt,
		Capacity:   call.Capacity,
		SelfPeerID: string(v.Self),
		Peers:      httpconv.CallPeers(r.Peers),
		Chat:       CallChatMessages(v.Chat),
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
	if r.GuestLink != nil && !v.ForGuest {
		link := httpconv.GuestLink(*r.GuestLink, publicURL)
		out.GuestLink = &link
	}
	return out
}

// CallGuestLink — call.guest_link; Link = nil — ссылку отозвали.
func CallGuestLink(ev call.GuestLinkChanged) dto.CallGuestLinkPayload {
	out := dto.CallGuestLinkPayload{CallID: dto.UUID(ev.CallID)}
	if ev.Link != nil {
		link := httpconv.GuestLink(*ev.Link, ev.BaseURL)
		out.Link = &link
	}
	return out
}

// CallEndedEvent — call.ended по событию закрытия комнаты. Длительность —
// только у состоявшегося разговора (hangup, ended).
func CallEndedEvent(ev call.CallEnded) dto.CallEndedPayload {
	out := dto.CallEndedPayload{
		CallID: dto.UUID(ev.CallID),
		ChatID: ev.ChatID,
		Reason: dto.CallEndReason(ev.Reason),
	}
	if ev.HasConversation() {
		sec := int(ev.Duration / time.Second)
		out.DurationSec = &sec
	}
	return out
}

// PresenceUser — статус одного пользователя; last_seen_at только у того, кто
// не в сети (и если известен).
func PresenceUser(st presence.Status) dto.PresenceUser {
	out := dto.PresenceUser{UserID: st.UserID, Online: st.Online}
	if !st.Online && !st.LastSeenAt.IsZero() {
		at := st.LastSeenAt.UTC()
		out.LastSeenAt = &at
	}
	return out
}

// CallSignal — call.signal адресату; данные пересылаются как есть (пустые —
// null).
func CallSignal(ev call.Signal) dto.CallSignalPayload {
	data := json.RawMessage(ev.Data)
	if len(data) == 0 {
		data = json.RawMessage("null")
	}
	return dto.CallSignalPayload{
		CallID:     dto.UUID(ev.CallID),
		FromPeerID: string(ev.From),
		Kind:       dto.SignalKind(ev.Kind),
		Data:       data,
	}
}

// PresenceSnapshot — presence.snapshot; список всегда не nil.
func PresenceSnapshot(users []presence.Status) dto.PresenceSnapshotPayload {
	out := dto.PresenceSnapshotPayload{Users: make([]dto.PresenceUser, 0, len(users))}
	for _, st := range users {
		out.Users = append(out.Users, PresenceUser(st))
	}
	return out
}

// ErrorCode переводит доменную ошибку команды в код ошибки протокола.
// Незнакомая ошибка — internal.
func ErrorCode(err error) dto.ErrorCode {
	switch {
	case errors.Is(err, ErrBadRequest):
		return dto.ErrBadRequest
	case errors.Is(err, user.ErrUnauthorized):
		return dto.ErrUnauthorized
	case errors.Is(err, chat.ErrNotMember):
		return dto.ErrForbidden
	case errors.Is(err, chat.ErrChatNotFound):
		return dto.ErrNotFound
	case errors.Is(err, call.ErrRoomFull):
		return dto.ErrRoomFull
	case errors.Is(err, call.ErrScreenBusy):
		return dto.ErrScreenBusy
	case errors.Is(err, call.ErrGuestScreen):
		return dto.ErrForbidden
	case errors.Is(err, call.ErrNotInCall):
		return dto.ErrNotInCall
	case errors.Is(err, call.ErrCallNotFound), errors.Is(err, call.ErrPeerNotFound):
		return dto.ErrNotFound
	case errors.Is(err, call.ErrChatForbidden):
		return dto.ErrForbidden
	case errors.Is(err, call.ErrCallNotActive):
		// В чате звонит неотвеченный личный вызов: обычным входом в него не попасть.
		return dto.ErrBusy
	case errors.Is(err, call.ErrUnavailable):
		// Сервер останавливается и уже закрыл все звонки (call.ended {ended}).
		return dto.ErrCallEnded
	case errors.Is(err, call.ErrBusy):
		// У звонящего уже есть неотвеченный вызов или в чате идёт вызов/звонок.
		return dto.ErrBusy
	case errors.Is(err, call.ErrCallEnded):
		// Вызов уже принят (другой вкладкой), отклонён, отменён или истёк.
		return dto.ErrCallEnded
	case errors.Is(err, call.ErrNotDirect):
		return dto.ErrBadRequest
	case errors.Is(err, call.ErrNotCallee):
		return dto.ErrForbidden
	case errors.Is(err, call.ErrPeerOverloaded):
		// Очередь адресата call.signal близка к пределу: отправитель шлёт
		// быстрее, чем адресат принимает. Без штрафа (strikes) — это не
		// превышение собственного лимита команд.
		return dto.ErrRateLimited
	}
	return dto.ErrInternal
}

// errorMessages — тексты ошибок команд для человека.
var errorMessages = map[dto.ErrorCode]string{
	dto.ErrBadRequest:   "Некорректная команда.",
	dto.ErrUnauthorized: "Требуется вход.",
	dto.ErrForbidden:    "Недостаточно прав.",
	dto.ErrNotFound:     "Не найдено.",
	dto.ErrRoomFull:     "В звонке нет свободных мест.",
	dto.ErrNotInCall:    "Вы не в этом звонке.",
	dto.ErrScreenBusy:   "Экран уже показывает другой участник.",
	dto.ErrBusy:         "Уже идёт другой вызов.",
	dto.ErrCallEnded:    "Звонок уже закончился.",
	dto.ErrRateLimited:  "Слишком много команд, подождите немного.",
	dto.ErrInternal:     "Внутренняя ошибка сервера.",
}

// ErrorMessage — текст ошибки на русском для кода протокола.
func ErrorMessage(code dto.ErrorCode) string {
	if m, ok := errorMessages[code]; ok {
		return m
	}
	return errorMessages[dto.ErrInternal]
}
