package chat

import (
	"context"
	"fmt"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

// AddCallRecord пишет итог звонка в чат системным сообщением от authorID
// (call_ended — состоявшийся звонок, call_missed — несостоявшийся личный
// вызов) и рассылает message.new участникам. Вставка сериализована с
// обычными сообщениями: транзакция начинается с блокировки строки чата (FOR
// UPDATE), поэтому id растут в порядке фиксации. Участникам, от которых
// личный чат был скрыт (ещё ни одного сообщения), сначала уходит
// chat.created. Указатель прочтения автора не двигается: собственные
// сообщения в непрочитанные не входят.
//
// Вызывает сигнализация звонков (порт call.CallRecorder) после закрытия
// комнаты; автор может уже не быть участником группы (его удалили — и это
// закрыло звонок), поэтому участие автора не проверяется.
func (s *Service) AddCallRecord(ctx context.Context, chatID, authorID int64, ev chat.SystemEvent) error {
	if ev.Type != chat.EventCallEnded && ev.Type != chat.EventCallMissed {
		return fmt.Errorf("chat: %q is not a call record", ev.Type)
	}
	return s.inTx(ctx, func(ctx context.Context, out *outbox) error {
		before, err := s.chats.GetForUpdate(ctx, chatID)
		if err != nil {
			return err
		}
		msg, err := s.messages.InsertSystem(ctx, chatID, authorID, ev)
		if err != nil {
			return err
		}
		ids, err := s.members.IDs(ctx, chatID)
		if err != nil {
			return err
		}
		var revealed []int64
		for _, id := range ids {
			if !before.VisibleTo(id) {
				revealed = append(revealed, id)
			}
		}
		out.chatCreated(chatID, revealed)
		out.send(ids, chat.MessageNew{Message: msg})
		// Первая запись о звонке в личном чате открывает статусы друг друга.
		if !before.IsGroup() && before.LastMessageID == 0 {
			out.contactsChanged(ids)
		}
		return nil
	})
}
