package chat

import (
	"context"
	"errors"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

// Members — участники чата (владелец первым); не участник — ErrChatNotFound.
func (s *Service) Members(ctx context.Context, me, chatID int64) ([]chat.MemberProfile, error) {
	list, err := s.members.List(ctx, chatID)
	if err != nil {
		return nil, err
	}
	for _, m := range list {
		if m.User.ID == me {
			return list, nil
		}
	}
	return nil, chat.ErrChatNotFound
}

// AddMembers добавляет участников в группу (только владелец). Уже состоящие
// игнорируются; кого-то нет — ошибка поля user_ids = not_found, никто не
// добавлен. Если добавлен хоть кто-то — системное members_added и указатели
// новичков на него; новичкам — chat.created (без message.new: системное уже
// их last_message), прежним участникам — message.new и chat.updated.
// Возвращает полный список участников.
func (s *Service) AddMembers(ctx context.Context, me, chatID int64, userIDs []int64) ([]chat.MemberProfile, error) {
	var res []chat.MemberProfile
	err := s.inTx(ctx, func(ctx context.Context, out *outbox) error {
		if _, err := s.lockGroupAsMember(ctx, chatID, me, true); err != nil {
			return err
		}
		added, err := s.members.Add(ctx, chatID, userIDs)
		if errors.Is(err, chat.ErrUserNotFound) {
			return chat.FieldError("user_ids", field.ErrNotFound)
		}
		if err != nil {
			return err
		}
		if len(added) > 0 {
			if err := s.announceAdded(ctx, out, chatID, me, added); err != nil {
				return err
			}
		}
		res, err = s.members.List(ctx, chatID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// announceAdded пишет members_added, подтягивает указатели новичков и ставит в
// очередь события о добавлении.
func (s *Service) announceAdded(ctx context.Context, out *outbox, chatID, me int64, added []int64) error {
	msg, err := s.messages.InsertSystem(ctx, chatID, me, chat.SystemEvent{Type: chat.EventMembersAdded, UserIDs: added})
	if err != nil {
		return err
	}
	if err := s.members.CatchUp(ctx, chatID, added); err != nil {
		return err
	}
	ids, err := s.members.IDs(ctx, chatID)
	if err != nil {
		return err
	}
	old := without(ids, added)
	out.chatCreated(chatID, added)
	out.send(old, chat.MessageNew{Message: msg})
	out.chatUpdated(chatID, old)
	out.contactsChanged(ids)
	return nil
}

// RemoveMember удаляет участника группы или (userID = me) выходит из неё.
// Удалить другого может только владелец; userID не участник —
// ErrChatNotFound. Выход владельца при других участниках —
// chat.ErrOwnerMustTransfer; если владелец остался один, его выход удаляет
// группу вместе с перепиской — без системного сообщения, ему — chat.removed.
// Иначе системное member_removed или member_left; удалённому — chat.removed,
// оставшимся — message.new и chat.updated. В конце удалённого выводят из
// звонка группы.
func (s *Service) RemoveMember(ctx context.Context, me, chatID, userID int64) error {
	leaving := userID == me
	return s.inTx(ctx, func(ctx context.Context, out *outbox) error {
		if _, err := s.lockGroupAsMember(ctx, chatID, me, !leaving); err != nil {
			return err
		}
		ev := chat.SystemEvent{Type: chat.EventMemberRemoved, UserID: userID}
		if leaving {
			ev = chat.SystemEvent{Type: chat.EventMemberLeft}
		}
		groupDeleted, err := s.members.Remove(ctx, chatID, userID)
		if err != nil {
			if errors.Is(err, chat.ErrNotMember) {
				return chat.ErrChatNotFound
			}
			return err
		}
		out.send([]int64{userID}, chat.ChatRemoved{ChatID: chatID})
		// Владелец вышел последним — группа удалена вместе с перепиской: остальных
		// нет, системное сообщение некому показывать.
		var rest []int64
		if !groupDeleted {
			if rest, err = s.systemChange(ctx, out, chatID, me, ev); err != nil {
				return err
			}
		}
		out.leaveCall(chatID, userID)
		out.contactsChanged(append([]int64{userID}, rest...))
		return nil
	})
}

// TransferOwnership передаёт группу участнику newOwnerID (только владелец);
// прежний остаётся участником. Не участник — ошибка поля user_id =
// not_member, себе — user_id = self. Системное owner_changed, участникам —
// message.new и chat.updated.
func (s *Service) TransferOwnership(ctx context.Context, me, chatID, newOwnerID int64) (chat.View, error) {
	var res chat.View
	err := s.inTx(ctx, func(ctx context.Context, out *outbox) error {
		if _, err := s.lockGroupAsMember(ctx, chatID, me, true); err != nil {
			return err
		}
		if newOwnerID == me {
			return chat.FieldError("user_id", field.ErrSelf)
		}
		if err := s.members.TransferOwnership(ctx, chatID, newOwnerID); err != nil {
			if errors.Is(err, chat.ErrNotMember) {
				return chat.FieldError("user_id", field.ErrNotMember)
			}
			return err
		}
		if _, err := s.systemChange(ctx, out, chatID, me, chat.SystemEvent{Type: chat.EventOwnerChanged, UserID: newOwnerID}); err != nil {
			return err
		}
		var err error
		res, err = s.chats.GetView(ctx, chatID, me)
		return err
	})
	if err != nil {
		return chat.View{}, err
	}
	return res, nil
}
