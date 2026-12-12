package call

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
)

// Гости в сигнализации (api/PROTOCOL.md §8). Гость живёт только ради одного
// звонка, поэтому его токен и соединение гаснут вместе с его участием:
//
//   - сам вышел (call.leave, PeerLeft{left}) — токен гаснет, соединение
//     закрывается 4401 после ответа на call.leave (вернуться можно только по
//     ссылке заново, новой сессией);
//   - звонок закончился (CallEnded, в том числе CloseAll при остановке) —
//     гаснут все токены звонка, соединения всех его гостей закрываются 4401
//     после call.ended;
//   - вход в уже закрытую комнату (JoinGuest → ErrCallNotFound) или с уже
//     погасшей сессией (вторая вкладка, прошедшая guest.auth до гашения;
//     user.ErrUnauthorized) — как конец звонка для одного гостя.
//
// Обрыв (PeerLeft{lost} после ReconnectGrace) токен не гасит: гость может
// переподключиться и войти снова, пока идёт звонок. Отзыв ссылки вошедших
// не трогает.
//
// Всё это — только память и неблокирующие вызовы. По событиям операции
// (уход, конец звонка) — под mu сразу после постановки её кадров
// (publishFrames → dropGuests): токен гаснет атомарно с уходом, а закрытие
// соединения ставится после уже поставленных кадров (call.peer.left,
// call.ended). Исключение — неудачный вход (JoinGuest): там гашение идёт
// после joined, уже вне mu; это безопасно, потому что гость в комнату не
// вошёл, а гашение и закрытие идемпотентны.

// dropGuests гасит токены и закрывает соединения гостей по событиям
// операции (вызывается из publishFrames под mu).
func (s *Signaling) dropGuests(ctx context.Context, events []call.Event) {
	if s.guestTok == nil && s.guestConn == nil {
		return
	}
	for _, e := range events {
		switch ev := e.(type) {
		case call.PeerLeft:
			if ev.Peer.IsGuest && ev.Reason == call.LeftByUser {
				s.guestGone(ctx, ev.Peer.ID)
			}
		case call.CallEnded:
			if ev.Kind == call.KindDirect {
				// В личном звонке и вызове гостей нет (ссылка — только у
				// группы): гасить и закрывать нечего.
				continue
			}
			if s.guestTok != nil {
				s.guestTok.RevokeCall(ev.CallID)
			}
			if s.guestConn != nil {
				s.guestConn.CloseGuestCall(ctx, ev.CallID)
			}
		}
	}
}

// guestGone гасит токен гостя peer и закрывает его соединение.
func (s *Signaling) guestGone(ctx context.Context, peer call.PeerID) {
	if s.guestTok != nil {
		s.guestTok.RevokePeer(peer)
	}
	if s.guestConn != nil {
		s.guestConn.CloseGuestPeer(ctx, peer)
	}
}

// PublishGuestLink рассылает текущую гостевую ссылку комнаты callID
// соединениям пользователей в звонке (call.guest_link; гостям — нет).
// Реализует call.GuestLinkPublisher для usecase guest.
//
// Снимок перечитывается и кадр ставится под mu — той же блокировкой, под
// которой вход ставит call.state. Поэтому вошедший одновременно с созданием
// или отзывом ссылки получает либо call.state уже с новой ссылкой, либо
// call.guest_link после своего call.state; при одновременных создании и
// отзыве последний кадр у каждого несёт итоговую ссылку (или null).
// Комнаты нет — рассылать нечего (её конец сообщит call.ended).
func (s *Signaling) PublishGuestLink(ctx context.Context, callID call.ID, baseURL string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.calls.Snapshot(ctx, callID)
	if err != nil {
		return
	}
	conns := make([]realtime.ConnID, 0, len(snap.Peers))
	for _, p := range snap.Peers {
		if !p.IsGuest && p.ConnID != "" {
			conns = append(conns, realtime.ConnID(p.ConnID))
		}
	}
	if len(conns) == 0 {
		return
	}
	s.events.ToConns(ctx, conns, call.GuestLinkChanged{CallID: snap.ID, Link: snap.GuestLink, BaseURL: baseURL})
}

var _ call.GuestLinkPublisher = (*Signaling)(nil)
