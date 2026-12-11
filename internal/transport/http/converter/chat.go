package converter

import (
	"fmt"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// Chat — чат глазами viewerID. callSummary — идущий звонок в чате (nil — нет).
func Chat(v chat.View, callSummary *call.Summary, viewerID int64) (dto.Chat, error) {
	out := dto.Chat{
		Id:                      v.Chat.ID,
		Type:                    dto.ChatTypeDirect,
		OwnerId:                 v.Chat.OwnerID,
		MemberCount:             v.MemberCount,
		UnreadCount:             v.UnreadCount,
		MyLastReadMessageId:     v.MyLastReadMessageID,
		OthersLastReadMessageId: v.OthersLastReadMessageID,
		CreatedAt:               v.Chat.CreatedAt,
	}
	if v.Chat.IsGroup() {
		out.Type = dto.ChatTypeGroup
		title := v.Chat.Title
		out.Title = &title
	} else if v.Peer != nil {
		peer := User(*v.Peer)
		out.Peer = &peer
	}
	if v.LastMessage != nil {
		msg, err := Message(*v.LastMessage, viewerID)
		if err != nil {
			return dto.Chat{}, fmt.Errorf("chat %d last message: %w", v.Chat.ID, err)
		}
		out.LastMessage = &msg
	}
	if callSummary != nil {
		s := CallSummary(*callSummary)
		out.Call = &s
	}
	return out, nil
}

// Member — участник чата.
func Member(m chat.MemberProfile) dto.Member {
	return dto.Member{User: User(m.User), IsOwner: m.IsOwner, JoinedAt: m.JoinedAt}
}

// Members переводит список участников.
func Members(ms []chat.MemberProfile) []dto.Member {
	out := make([]dto.Member, 0, len(ms))
	for _, m := range ms {
		out = append(out, Member(m))
	}
	return out
}

// Message — сообщение глазами viewerID (поле mine у реакций).
func Message(m chat.Message, viewerID int64) (dto.Message, error) {
	out := dto.Message{
		Id:        m.ID,
		ChatId:    m.ChatID,
		AuthorId:  m.AuthorID,
		Kind:      dto.MessageKindText,
		Reactions: Reactions(m.Reactions, viewerID),
		CreatedAt: m.CreatedAt,
	}
	if m.Kind == chat.KindSystem {
		out.Kind = dto.MessageKindSystem
		// У системного сообщения нет текста, ответа, client_id и реакций.
		out.Reactions = []dto.Reaction{}
		if m.System == nil {
			return dto.Message{}, fmt.Errorf("system message %d without event", m.ID)
		}
		ev, err := SystemEvent(*m.System)
		if err != nil {
			return dto.Message{}, fmt.Errorf("system message %d: %w", m.ID, err)
		}
		out.System = &ev
		return out, nil
	}

	text := m.Text
	out.Text = &text
	if m.ReplyTo != nil {
		out.ReplyTo = &dto.ReplyPreview{Id: m.ReplyTo.MessageID, AuthorId: m.ReplyTo.AuthorID, Text: m.ReplyTo.Text}
	}
	if !m.ClientID.IsZero() {
		id := openapi_types.UUID(m.ClientID)
		out.ClientId = &id
	}
	return out, nil
}

// Messages переводит страницу сообщений.
func Messages(ms []chat.Message, viewerID int64) ([]dto.Message, error) {
	out := make([]dto.Message, 0, len(ms))
	for _, m := range ms {
		msg, err := Message(m, viewerID)
		if err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, nil
}

// Reactions — реакции по видам; mine вычисляется для viewerID. Всегда не nil.
func Reactions(groups []chat.ReactionGroup, viewerID int64) []dto.Reaction {
	out := make([]dto.Reaction, 0, len(groups))
	for _, g := range groups {
		if len(g.UserIDs) == 0 {
			continue
		}
		userIDs := make([]int64, len(g.UserIDs))
		copy(userIDs, g.UserIDs)
		out = append(out, dto.Reaction{
			Emoji:   dto.Emoji(g.Emoji),
			Count:   len(userIDs),
			Mine:    g.Has(viewerID),
			UserIds: userIDs,
		})
	}
	return out
}

// MessageReactions — ответ на PUT/DELETE реакции и полезная нагрузка message.reaction.
func MessageReactions(chatID, messageID int64, groups []chat.ReactionGroup, viewerID int64) dto.MessageReactions {
	return dto.MessageReactions{ChatId: chatID, MessageId: messageID, Reactions: Reactions(groups, viewerID)}
}

// SystemEvent собирает вариант объединения SystemEvent по виду события.
func SystemEvent(e chat.SystemEvent) (dto.SystemEvent, error) {
	var out dto.SystemEvent
	var err error
	switch e.Type {
	case chat.EventGroupCreated:
		err = out.FromSystemGroupCreated(dto.SystemGroupCreated{
			Event: dto.SystemGroupCreatedEventGroupCreated,
		})
	case chat.EventMembersAdded:
		if len(e.UserIDs) == 0 {
			return out, fmt.Errorf("%s without user ids", e.Type)
		}
		userIDs := make([]int64, len(e.UserIDs))
		copy(userIDs, e.UserIDs)
		err = out.FromSystemMembersAdded(dto.SystemMembersAdded{
			Event: dto.SystemMembersAddedEventMembersAdded, UserIds: userIDs,
		})
	case chat.EventMemberRemoved:
		err = out.FromSystemMemberRemoved(dto.SystemMemberRemoved{
			Event: dto.SystemMemberRemovedEventMemberRemoved, UserId: e.UserID,
		})
	case chat.EventMemberLeft:
		err = out.FromSystemMemberLeft(dto.SystemMemberLeft{
			Event: dto.SystemMemberLeftEventMemberLeft,
		})
	case chat.EventGroupRenamed:
		err = out.FromSystemGroupRenamed(dto.SystemGroupRenamed{
			Event: dto.SystemGroupRenamedEventGroupRenamed, Title: e.Title,
		})
	case chat.EventOwnerChanged:
		err = out.FromSystemOwnerChanged(dto.SystemOwnerChanged{
			Event: dto.SystemOwnerChangedEventOwnerChanged, UserId: e.UserID,
		})
	case chat.EventCallEnded:
		err = out.FromSystemCallEnded(dto.SystemCallEnded{
			Event: dto.SystemCallEndedEventCallEnded, DurationSec: e.DurationSec,
		})
	case chat.EventCallMissed:
		err = out.FromSystemCallMissed(dto.SystemCallMissed{
			Event: dto.SystemCallMissedEventCallMissed, Reason: dto.SystemCallMissedReason(e.MissedReason),
		})
	default:
		return out, fmt.Errorf("unknown system event %q", e.Type)
	}
	if err != nil {
		return out, fmt.Errorf("encode %s: %w", e.Type, err)
	}
	return out, nil
}
