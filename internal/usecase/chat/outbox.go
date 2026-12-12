package chat

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
)

// viewKind — какое событие с чатом глазами получателя отправить.
type viewKind int

const (
	viewCreated viewKind = iota + 1
	viewUpdated
)

// delivery — одна рассылка: готовое событие списку получателей или событие
// с чатом глазами каждого получателя (читается после фиксации).
type delivery struct {
	to    []int64
	event realtime.Event

	viewChat int64
	view     viewKind

	// removedFromCall — после рассылки вывести пользователя из звонка чата.
	removedFromCall bool
	// contactsChanged — у получателей изменился круг видимости присутствия.
	contactsChanged bool
}

// outbox — события, накопленные в транзакции; рассылаются после фиксации в
// порядке добавления.
type outbox struct {
	items []delivery
}

// send — одно и то же событие всем получателям (кадр кодируется один раз).
func (o *outbox) send(to []int64, e realtime.Event) {
	if len(to) == 0 {
		return
	}
	o.items = append(o.items, delivery{to: to, event: e})
}

// chatCreated — chat.created каждому получателю с его видом чата.
func (o *outbox) chatCreated(chatID int64, to []int64) {
	if len(to) == 0 {
		return
	}
	o.items = append(o.items, delivery{to: to, viewChat: chatID, view: viewCreated})
}

// chatUpdated — chat.updated каждому получателю с его видом чата.
func (o *outbox) chatUpdated(chatID int64, to []int64) {
	if len(to) == 0 {
		return
	}
	o.items = append(o.items, delivery{to: to, viewChat: chatID, view: viewUpdated})
}

// leaveCall — вывести пользователя из звонка чата (CallRoster).
func (o *outbox) leaveCall(chatID, userID int64) {
	o.items = append(o.items, delivery{to: []int64{userID}, viewChat: chatID, removedFromCall: true})
}

// contactsChanged — у пользователей изменился круг видимости присутствия
// (PresenceNotifier).
func (o *outbox) contactsChanged(userIDs []int64) {
	if len(userIDs) == 0 {
		return
	}
	o.items = append(o.items, delivery{to: userIDs, contactsChanged: true})
}

// flush рассылает накопленное. Ошибка чтения вида чата не отменяет уже
// зафиксированное изменение: событие этому получателю пропускается (клиент
// догонит состояние через REST), остальным уходит.
func (s *Service) flush(ctx context.Context, o *outbox) {
	for _, d := range o.items {
		switch {
		case d.removedFromCall:
			s.calls.RemoveUser(ctx, d.viewChat, d.to[0])
		case d.contactsChanged:
			s.presence.ContactsChanged(ctx, d.to)
		case d.event != nil && len(d.to) == 1:
			s.events.ToUser(ctx, d.to[0], d.event)
		case d.event != nil:
			s.events.ToUsers(ctx, d.to, d.event)
		default:
			for _, userID := range d.to {
				v, err := s.chats.GetView(ctx, d.viewChat, userID)
				if err != nil {
					logger.Warn(ctx).Err(err).Int64("chat_id", d.viewChat).Int64("user_id", userID).
						Msg("chat view for realtime event failed")
					continue
				}
				if d.view == viewCreated {
					s.events.ToUser(ctx, userID, chat.ChatCreated{View: v, ViewerID: userID})
				} else {
					s.events.ToUser(ctx, userID, chat.ChatUpdated{View: v, ViewerID: userID})
				}
			}
		}
	}
}
