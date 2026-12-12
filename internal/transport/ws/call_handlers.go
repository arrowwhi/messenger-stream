package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
)

// CallService — сигнализация звонков (usecase call.Signaling): операции над
// комнатами вместе с рассылкой их итогов. Обработчики команд только
// разбирают нагрузку и переводят ошибки в коды; кому что разослать, решает
// сервис.
//
// Порт объявлен здесь, а не в ports.go: его реализует только сигнализация,
// тесты пакета подставляют свою реализацию без mockgen.
type CallService interface {
	Join(ctx context.Context, req calluc.JoinRequest) (call.ID, error)
	JoinGuest(ctx context.Context, req calluc.GuestJoinRequest) (call.ID, error)
	Leave(ctx context.Context, conn call.ConnID, callID call.ID) error
	Signal(ctx context.Context, conn call.ConnID, callID call.ID, to call.PeerID, kind call.SignalKind, data []byte) error
	SetMedia(ctx context.Context, conn call.ConnID, callID call.ID, muted, micAvailable bool) error
	StartScreen(ctx context.Context, conn call.ConnID, callID call.ID) error
	StopScreen(ctx context.Context, conn call.ConnID, callID call.ID) error
	SendChat(ctx context.Context, conn call.ConnID, callID call.ID, clientID call.ClientID, text string) error
	ConnectionLost(ctx context.Context, conn call.ConnID)
	UserReady(ctx context.Context, userID int64) ([]call.Summary, []call.RingStarted, error)
	Invite(ctx context.Context, req calluc.InviteRequest) (call.ID, error)
	Accept(ctx context.Context, req calluc.AcceptRequest) error
	Decline(ctx context.Context, conn call.ConnID, userID int64, callID call.ID) error
	Cancel(ctx context.Context, userID int64, callID call.ID) error
}

var _ CallService = (*calluc.Signaling)(nil)

// RegisterCalls подключает звонки к хабу (до старта, как Handle): команды
// call.join, call.leave, call.signal (со своим лимитом частоты
// SignalRateLimit/SignalRateBurst), call.media, call.screen.start,
// call.screen.stop, call.chat.send, личный вызов call.invite, call.accept,
// call.decline, call.cancel; на отключение соединения — ConnectionLost
// (место удерживается, участникам reconnecting); ready пользователя — идущие
// звонки в его чатах и звонящие ему вызовы.
//
// Гостю по PROTOCOL §8 доступны call.join {} (вход в комнату своей гостевой
// сессии, callHandlers.joinGuest), call.leave, call.signal, call.media и
// call.chat.send (AllowGuest); показ экрана, личный вызов, typing и прочее —
// forbidden от хаба. Чужой call_id и адресат из другой комнаты отклоняет
// сигнализация (по месту соединения). Токен гостя и его соединение гасит
// сигнализация при его выходе и конце звонка (через
// Hub.CloseGuestPeer/CloseGuestCall).
func RegisterCalls(h *Hub, svc CallService) {
	if h.started.Load() {
		panic("ws: RegisterCalls after the hub started serving")
	}
	ch := &callHandlers{svc: svc}
	h.ready = callReady{svc: svc}
	h.Handle(dto.TypeCallJoin, ch.join, AllowGuest())
	h.Handle(dto.TypeCallLeave, ch.leave, AllowGuest())
	h.Handle(dto.TypeCallSignalSend, ch.signal, AllowGuest(), OwnRateLimit(h.cfg.SignalRateLimit, h.cfg.SignalRateBurst))
	h.Handle(dto.TypeCallMedia, ch.media, AllowGuest())
	h.Handle(dto.TypeCallScreenStart, ch.screenStart)
	h.Handle(dto.TypeCallScreenStop, ch.screenStop)
	h.Handle(dto.TypeCallChatSend, ch.chatSend, AllowGuest())
	h.Handle(dto.TypeCallInvite, ch.invite)
	h.Handle(dto.TypeCallAccept, ch.accept)
	h.Handle(dto.TypeCallDecline, ch.decline)
	h.Handle(dto.TypeCallCancel, ch.cancel)
	h.OnDisconnect(func(ctx context.Context, c Client) {
		svc.ConnectionLost(ctx, call.ConnID(c.ConnID))
	})
}

// callReady — ReadyProvider: идущие звонки в чатах пользователя и звонящие
// ему вызовы (ready.ringing).
type callReady struct{ svc CallService }

func (r callReady) UserReady(ctx context.Context, userID int64) ([]call.Summary, []dto.CallRingPayload, error) {
	calls, ringing, err := r.svc.UserReady(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	var rings []dto.CallRingPayload
	for _, ev := range ringing {
		rings = append(rings, converter.Ring(ev))
	}
	return calls, rings, nil
}

// callHandlers — обработчики команд звонка.
type callHandlers struct{ svc CallService }

// peerIDPattern — PeerId из api/schemas/PeerId.yaml.
var peerIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// badRequest — ошибка нагрузки (bad_request).
func badRequest(format string, args ...any) error {
	return fmt.Errorf("%w: %s", converter.ErrBadRequest, fmt.Sprintf(format, args...))
}

// callIDOf — call_id из нагрузки; нулевой — поля не было.
func callIDOf(id dto.UUID) (call.ID, error) {
	if id == (dto.UUID{}) {
		return call.ID{}, badRequest("call_id is required")
	}
	return call.ID(id), nil
}

// join — call.join. Пользователь: {chat_id} → ack {call_id}, call.state;
// гость — {} (joinGuest).
func (ch *callHandlers) join(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	p, err := DecodePayload[dto.CallJoinPayload](raw)
	if err != nil {
		return Ack{}, err
	}
	if c.Guest != nil {
		return ch.joinGuest(ctx, c, p)
	}
	if p.ChatID == nil || *p.ChatID < 1 {
		return Ack{}, badRequest("chat_id must be positive")
	}
	id, err := ch.svc.Join(ctx, calluc.JoinRequest{ChatID: *p.ChatID, UserID: c.UserID, Conn: call.ConnID(c.ConnID)})
	if err != nil {
		return Ack{}, err
	}
	ack := dto.UUID(id)
	return Ack{CallID: &ack}, nil
}

// joinGuest — call.join {} гостя: вход в комнату его гостевой сессии
// (звонок, peer_id и имя — из guest.auth, c.Guest) → ack {call_id} и
// call.state без гостевой ссылки. chat_id гостю — bad_request. Мест нет —
// room_full; звонка уже нет — not_found, токен гаснет и соединение
// закрывается 4401 после ответа.
func (ch *callHandlers) joinGuest(ctx context.Context, c Client, p dto.CallJoinPayload) (Ack, error) {
	if p.ChatID != nil {
		return Ack{}, badRequest("guest call.join takes no chat_id")
	}
	g := c.Guest
	id, err := ch.svc.JoinGuest(ctx, calluc.GuestJoinRequest{
		CallID: g.Call.CallID, PeerID: g.Peer.ID, Name: g.Peer.Name, Conn: call.ConnID(c.ConnID),
	})
	if err != nil {
		return Ack{}, err
	}
	ack := dto.UUID(id)
	return Ack{CallID: &ack}, nil
}

// leave — call.leave {call_id}.
func (ch *callHandlers) leave(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	p, err := DecodePayload[dto.CallIDPayload](raw)
	if err != nil {
		return Ack{}, err
	}
	id, err := callIDOf(p.CallID)
	if err != nil {
		return Ack{}, err
	}
	return Ack{}, ch.svc.Leave(ctx, call.ConnID(c.ConnID), id)
}

// signal — call.signal {call_id, to_peer_id, kind, data}: data — объект или
// null, не разбирается. Размер кадра (64 КБ) ограничивает хаб при чтении.
func (ch *callHandlers) signal(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	p, err := DecodePayload[dto.CallSignalCommandPayload](raw)
	if err != nil {
		return Ack{}, err
	}
	id, err := callIDOf(p.CallID)
	if err != nil {
		return Ack{}, err
	}
	if !peerIDPattern.MatchString(p.ToPeerID) {
		return Ack{}, badRequest("invalid to_peer_id")
	}
	kind := call.SignalKind(p.Kind)
	if !kind.Valid() {
		return Ack{}, badRequest("invalid kind")
	}
	data := bytes.TrimSpace(p.Data)
	if len(data) == 0 || (data[0] != '{' && !bytes.Equal(data, []byte("null"))) {
		return Ack{}, badRequest("data must be an object or null")
	}
	return Ack{}, ch.svc.Signal(ctx, call.ConnID(c.ConnID), id, call.PeerID(p.ToPeerID), kind, data)
}

// mediaPayload — call.media с обязательными полями (указатели отличают
// отсутствие поля от false).
type mediaPayload struct {
	CallID       dto.UUID `json:"call_id"`
	Muted        *bool    `json:"muted"`
	MicAvailable *bool    `json:"mic_available"`
}

// media — call.media {call_id, muted, mic_available}.
func (ch *callHandlers) media(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	p, err := DecodePayload[mediaPayload](raw)
	if err != nil {
		return Ack{}, err
	}
	id, err := callIDOf(p.CallID)
	if err != nil {
		return Ack{}, err
	}
	if p.Muted == nil || p.MicAvailable == nil {
		return Ack{}, badRequest("muted and mic_available are required")
	}
	return Ack{}, ch.svc.SetMedia(ctx, call.ConnID(c.ConnID), id, *p.Muted, *p.MicAvailable)
}

// screenStart — call.screen.start {call_id}: занят — screen_busy.
func (ch *callHandlers) screenStart(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	p, err := DecodePayload[dto.CallIDPayload](raw)
	if err != nil {
		return Ack{}, err
	}
	id, err := callIDOf(p.CallID)
	if err != nil {
		return Ack{}, err
	}
	return Ack{}, ch.svc.StartScreen(ctx, call.ConnID(c.ConnID), id)
}

// screenStop — call.screen.stop {call_id}.
func (ch *callHandlers) screenStop(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	p, err := DecodePayload[dto.CallIDPayload](raw)
	if err != nil {
		return Ack{}, err
	}
	id, err := callIDOf(p.CallID)
	if err != nil {
		return Ack{}, err
	}
	return Ack{}, ch.svc.StopScreen(ctx, call.ConnID(c.ConnID), id)
}

// chatSend — call.chat.send {call_id, client_id, text}: текст 1–1000
// символов после обрезки; в личном звонке — forbidden.
func (ch *callHandlers) chatSend(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	p, err := DecodePayload[dto.CallChatSendPayload](raw)
	if err != nil {
		return Ack{}, err
	}
	id, err := callIDOf(p.CallID)
	if err != nil {
		return Ack{}, err
	}
	if p.ClientID == (dto.UUID{}) {
		return Ack{}, badRequest("client_id is required")
	}
	if err := call.ValidateChatText(p.Text); err != nil {
		return Ack{}, badRequest("text: %v", err)
	}
	return Ack{}, ch.svc.SendChat(ctx, call.ConnID(c.ConnID), id, call.ClientID(p.ClientID), p.Text)
}

// invite — call.invite {chat_id} → ack {call_id}: личный вызов (в группе —
// bad_request). Звонящему — call.state (ringing) или, если вызываемый занят,
// сразу call.ended {busy}.
func (ch *callHandlers) invite(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	p, err := DecodePayload[dto.ChatIDPayload](raw)
	if err != nil {
		return Ack{}, err
	}
	if p.ChatID < 1 {
		return Ack{}, badRequest("chat_id must be positive")
	}
	id, err := ch.svc.Invite(ctx, calluc.InviteRequest{ChatID: p.ChatID, UserID: c.UserID, Conn: call.ConnID(c.ConnID)})
	if err != nil {
		return Ack{}, err
	}
	ack := dto.UUID(id)
	return Ack{CallID: &ack}, nil
}

// accept — call.accept {call_id}: вызов уже принят или закончился —
// call_ended.
func (ch *callHandlers) accept(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	id, err := ch.callID(raw)
	if err != nil {
		return Ack{}, err
	}
	return Ack{}, ch.svc.Accept(ctx, calluc.AcceptRequest{CallID: id, UserID: c.UserID, Conn: call.ConnID(c.ConnID)})
}

// decline — call.decline {call_id} (только вызываемый).
func (ch *callHandlers) decline(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	id, err := ch.callID(raw)
	if err != nil {
		return Ack{}, err
	}
	return Ack{}, ch.svc.Decline(ctx, call.ConnID(c.ConnID), c.UserID, id)
}

// cancel — call.cancel {call_id} (только звонящий).
func (ch *callHandlers) cancel(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	id, err := ch.callID(raw)
	if err != nil {
		return Ack{}, err
	}
	return Ack{}, ch.svc.Cancel(ctx, c.UserID, id)
}

// callID — call_id из нагрузки {call_id}.
func (ch *callHandlers) callID(raw json.RawMessage) (call.ID, error) {
	p, err := DecodePayload[dto.CallIDPayload](raw)
	if err != nil {
		return call.ID{}, err
	}
	return callIDOf(p.CallID)
}
