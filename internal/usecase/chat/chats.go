package chat

import (
	"context"
	"errors"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

// ChatPage — страница списка чатов; NextCursor пуст — дальше ничего нет.
type ChatPage struct {
	Items      []chat.View
	NextCursor string
}

// ListChats — страница чатов пользователя me (limit 0 — по умолчанию).
// Испорченный курсор — ErrInvalidCursor.
func (s *Service) ListChats(ctx context.Context, me int64, limit int, cursor string) (ChatPage, error) {
	after, err := decodeListCursor(cursor)
	if err != nil {
		return ChatPage{}, err
	}
	items, next, err := s.chats.ListViews(ctx, me, after, pageLimit(limit))
	if err != nil {
		return ChatPage{}, err
	}
	if items == nil {
		items = []chat.View{}
	}
	return ChatPage{Items: items, NextCursor: encodeListCursor(next)}, nil
}

// GetChat — чат глазами участника; не участник — ErrChatNotFound.
func (s *Service) GetChat(ctx context.Context, me, chatID int64) (chat.View, error) {
	return s.chats.GetView(ctx, chatID, me)
}

// OpenDirect возвращает личный чат с peerID или создаёт его (created). С собой
// — ошибка поля user_id = self, собеседника нет — user_id = not_found. Новый
// чат собеседник не видит до первого сообщения, поэтому chat.created уходит
// только создавшему (в другие его вкладки).
func (s *Service) OpenDirect(ctx context.Context, me, peerID int64) (chat.View, bool, error) {
	if me == peerID {
		return chat.View{}, false, chat.FieldError("user_id", field.ErrSelf)
	}
	c, created, err := s.chats.OpenDirect(ctx, me, peerID)
	switch {
	case errors.Is(err, chat.ErrSelfChat):
		return chat.View{}, false, chat.FieldError("user_id", field.ErrSelf)
	case errors.Is(err, chat.ErrUserNotFound):
		return chat.View{}, false, chat.FieldError("user_id", field.ErrNotFound)
	case err != nil:
		return chat.View{}, false, err
	}
	v, err := s.chats.GetView(ctx, c.ID, me)
	if err != nil {
		return chat.View{}, false, err
	}
	if created {
		s.events.ToUser(ctx, me, chat.ChatCreated{View: v, ViewerID: me})
	}
	return v, created, nil
}

// CreateGroup создаёт группу: владелец — me, участники — memberIDs (без себя
// и повторов). В той же транзакции — системные group_created и, если есть
// участники, members_added; указатели всех подтягиваются на последнее
// сообщение. Всем участникам, включая создателя, — chat.created.
func (s *Service) CreateGroup(ctx context.Context, me int64, title string, memberIDs []int64) (chat.View, error) {
	title = chat.NormalizeTitle(title)
	if err := chat.ValidateTitle(title); err != nil {
		return chat.View{}, chat.FieldError("title", err)
	}
	ids := uniqueIDs(memberIDs, me)

	var res chat.View
	err := s.inTx(ctx, func(ctx context.Context, out *outbox) error {
		c, err := s.chats.CreateGroup(ctx, me, title, ids)
		if errors.Is(err, chat.ErrUserNotFound) {
			return chat.FieldError("member_ids", field.ErrNotFound)
		}
		if err != nil {
			return err
		}
		if _, err := s.messages.InsertSystem(ctx, c.ID, me, chat.SystemEvent{Type: chat.EventGroupCreated}); err != nil {
			return err
		}
		if len(ids) > 0 {
			if _, err := s.messages.InsertSystem(ctx, c.ID, me, chat.SystemEvent{Type: chat.EventMembersAdded, UserIDs: ids}); err != nil {
				return err
			}
		}
		everyone := append([]int64{me}, ids...)
		if err := s.members.CatchUp(ctx, c.ID, everyone); err != nil {
			return err
		}
		out.chatCreated(c.ID, everyone)
		out.contactsChanged(everyone)
		res, err = s.chats.GetView(ctx, c.ID, me)
		return err
	})
	if err != nil {
		return chat.View{}, err
	}
	return res, nil
}

// Rename переименовывает группу (только владелец; у личного чата —
// ErrGroupOnly) и пишет системное group_renamed. То же название — ничего не
// меняется и не рассылается.
func (s *Service) Rename(ctx context.Context, me, chatID int64, title string) (chat.View, error) {
	title = chat.NormalizeTitle(title)
	if err := chat.ValidateTitle(title); err != nil {
		return chat.View{}, chat.FieldError("title", err)
	}
	var res chat.View
	err := s.inTx(ctx, func(ctx context.Context, out *outbox) error {
		c, err := s.lockGroupAsMember(ctx, chatID, me, true)
		if err != nil {
			return err
		}
		if c.Title != title {
			if err := s.chats.Rename(ctx, chatID, title); err != nil {
				return err
			}
			if _, err := s.systemChange(ctx, out, chatID, me, chat.SystemEvent{Type: chat.EventGroupRenamed, Title: title}); err != nil {
				return err
			}
		}
		res, err = s.chats.GetView(ctx, chatID, me)
		return err
	})
	if err != nil {
		return chat.View{}, err
	}
	return res, nil
}

// systemChange пишет системное сообщение об изменении группы и ставит в
// очередь message.new и chat.updated всем текущим участникам; возвращает их.
func (s *Service) systemChange(ctx context.Context, out *outbox, chatID, actorID int64, ev chat.SystemEvent) ([]int64, error) {
	msg, err := s.messages.InsertSystem(ctx, chatID, actorID, ev)
	if err != nil {
		return nil, err
	}
	ids, err := s.members.IDs(ctx, chatID)
	if err != nil {
		return nil, err
	}
	out.send(ids, chat.MessageNew{Message: msg})
	out.chatUpdated(chatID, ids)
	return ids, nil
}
