package chat

import (
	"context"
	"errors"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

// History — страница истории чата для участника; не участник —
// ErrChatNotFound, больше одного курсора — ErrCursorConflict.
func (s *Service) History(ctx context.Context, me, chatID int64, q chat.HistoryQuery) (chat.HistoryPage, error) {
	cursors := 0
	for _, c := range []*int64{q.Before, q.After, q.Around} {
		if c != nil {
			cursors++
		}
	}
	if cursors > 1 {
		return chat.HistoryPage{}, ErrCursorConflict
	}
	if _, err := s.memberOf(ctx, chatID, me); err != nil {
		return chat.HistoryPage{}, err
	}
	page, err := s.messages.History(ctx, chatID, q)
	if err != nil {
		return chat.HistoryPage{}, err
	}
	if page.Items == nil {
		page.Items = []chat.Message{}
	}
	return page, nil
}

// SendInput — новое текстовое сообщение. ReplyToID 0 — не ответ.
type SendInput struct {
	ChatID    int64
	Text      string
	ReplyToID int64
	ClientID  chat.ClientID
}

// Send отправляет сообщение от me, идемпотентно по ClientID: повтор с тем же
// содержимым возвращает уже созданное (created = false) без рассылки и без
// сдвига указателя; с другим содержимым или в другом чате —
// chat.ErrIdempotencyConflict.
//
// В той же транзакции указатель прочтения автора сдвигается на его сообщение.
// После фиксации: участникам, от которых личный чат был скрыт (первое
// сообщение), — chat.created; всем участникам, включая другие вкладки автора,
// — message.new; если указатель автора вырос — chat.read.
func (s *Service) Send(ctx context.Context, me int64, in SendInput) (chat.Message, bool, error) {
	text := chat.NormalizeText(in.Text)
	if err := chat.ValidateText(text); err != nil {
		return chat.Message{}, false, chat.FieldError("text", err)
	}

	var (
		msg     chat.Message
		created bool
	)
	err := s.inTx(ctx, func(ctx context.Context, out *outbox) error {
		msg, created = chat.Message{}, false
		before, err := s.chats.GetForUpdate(ctx, in.ChatID)
		if err != nil {
			return err
		}
		if _, err := s.memberOf(ctx, in.ChatID, me); err != nil {
			return err
		}
		m, isNew, err := s.messages.InsertText(ctx, chat.NewText{
			ChatID: in.ChatID, AuthorID: me, Text: text, ReplyToID: in.ReplyToID, ClientID: in.ClientID,
		})
		if errors.Is(err, chat.ErrReplyNotFound) {
			return chat.FieldError("reply_to_id", field.ErrNotFound)
		}
		if err != nil {
			return err
		}
		if !isNew {
			if m.Kind != chat.KindText || m.Text != text || m.ReplyToID != in.ReplyToID {
				return chat.ErrIdempotencyConflict
			}
			msg = m
			return nil
		}
		msg, created = m, true

		advanced, err := s.members.AdvanceRead(ctx, in.ChatID, me, m.ID)
		if err != nil {
			return err
		}
		ids, err := s.members.IDs(ctx, in.ChatID)
		if err != nil {
			return err
		}
		var revealed []int64
		for _, id := range ids {
			if !before.VisibleTo(id) {
				revealed = append(revealed, id)
			}
		}
		out.chatCreated(in.ChatID, revealed)
		out.send(ids, chat.MessageNew{Message: m})
		if advanced {
			out.send(ids, chat.ChatRead{ChatID: in.ChatID, UserID: me, LastReadMessageID: m.ID})
		}
		if !before.IsGroup() && before.LastMessageID == 0 {
			// Первое сообщение в личном чате: собеседники начинают видеть
			// статус друг друга.
			out.contactsChanged(ids)
		}
		return nil
	})
	if err != nil {
		return chat.Message{}, false, err
	}
	return msg, created, nil
}

// MarkRead сдвигает указатель прочтения me до messageID (только вперёд;
// меньшее значение — без ошибки и без рассылки). Не участник —
// ErrChatNotFound, сообщение не из чата — ошибка поля message_id = not_found.
// Если указатель вырос — chat.read участникам.
func (s *Service) MarkRead(ctx context.Context, me, chatID, messageID int64) error {
	changed, err := s.members.AdvanceRead(ctx, chatID, me, messageID)
	switch {
	case errors.Is(err, chat.ErrNotMember):
		return chat.ErrChatNotFound
	case errors.Is(err, chat.ErrMessageNotFound):
		return chat.FieldError("message_id", field.ErrNotFound)
	case err != nil:
		return err
	}
	if !changed {
		return nil
	}
	// Указатель уже сдвинут: обрыв запроса не должен терять chat.read
	// (повтор клиента ничего не изменит и не разошлёт).
	ctx, cancel := detached(ctx)
	defer cancel()
	ids, err := s.members.IDs(ctx, chatID)
	if err != nil {
		return err
	}
	s.events.ToUsers(ctx, ids, chat.ChatRead{ChatID: chatID, UserID: me, LastReadMessageID: messageID})
	return nil
}

// MessageReactions — реакции сообщения после изменения.
type MessageReactions struct {
	ChatID    int64
	MessageID int64
	Reactions []chat.ReactionGroup
}

// SetReaction ставит или заменяет реакцию me. Эмодзи не из набора — ошибка
// поля emoji; нет сообщения или me не участник его чата —
// chat.ErrMessageNotFound; системное — ErrMessageIsSystem. Если что-то
// изменилось — каждому участнику message.reaction со своим mine.
func (s *Service) SetReaction(ctx context.Context, me, messageID int64, e chat.Emoji) (MessageReactions, error) {
	if err := chat.ValidateEmoji(e); err != nil {
		return MessageReactions{}, chat.FieldError("emoji", err)
	}
	return s.react(ctx, me, messageID, func(ctx context.Context, m chat.Message) (bool, error) {
		if m.Kind == chat.KindSystem {
			return false, ErrMessageIsSystem
		}
		return s.reactions.Set(ctx, messageID, me, e)
	})
}

// RemoveReaction снимает реакцию me, идемпотентно: если её не было, просто
// возвращает текущие реакции без рассылки.
func (s *Service) RemoveReaction(ctx context.Context, me, messageID int64) (MessageReactions, error) {
	return s.react(ctx, me, messageID, func(ctx context.Context, _ chat.Message) (bool, error) {
		return s.reactions.Remove(ctx, messageID, me)
	})
}

// react — общая часть изменения реакции: доступ к сообщению, изменение,
// итоговые реакции и рассылка, если изменилось.
func (s *Service) react(ctx context.Context, me, messageID int64,
	change func(ctx context.Context, m chat.Message) (bool, error),
) (MessageReactions, error) {
	var res MessageReactions
	err := s.inTx(ctx, func(ctx context.Context, out *outbox) error {
		res = MessageReactions{}
		// Блокировка строки сообщения: параллельные изменения реакций идут по
		// очереди, снимок ListByMessage содержит все зафиксированные до нас.
		m, err := s.messages.GetForUpdate(ctx, messageID)
		if err != nil {
			return err
		}
		ids, err := s.members.IDs(ctx, m.ChatID)
		if errors.Is(err, chat.ErrChatNotFound) || (err == nil && !contains(ids, me)) {
			return chat.ErrMessageNotFound
		}
		if err != nil {
			return err
		}
		changed, err := change(ctx, m)
		if err != nil {
			return err
		}
		groups, err := s.reactions.ListByMessage(ctx, messageID)
		if err != nil {
			return err
		}
		if groups == nil {
			groups = []chat.ReactionGroup{}
		}
		res = MessageReactions{ChatID: m.ChatID, MessageID: messageID, Reactions: groups}
		if changed {
			// mine у каждого свой — событие отдельно каждому участнику.
			for _, id := range ids {
				out.send([]int64{id}, chat.MessageReaction{
					ChatID: m.ChatID, MessageID: messageID, Reactions: groups, ViewerID: id,
				})
			}
		}
		return nil
	})
	return res, err
}
