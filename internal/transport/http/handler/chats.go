package handler

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
)

// ChatService — сценарии переписки (usecase chat.Service).
type ChatService interface {
	ListChats(ctx context.Context, me int64, limit int, cursor string) (chatuc.ChatPage, error)
	OpenDirect(ctx context.Context, me, peerID int64) (chat.View, bool, error)
	CreateGroup(ctx context.Context, me int64, title string, memberIDs []int64) (chat.View, error)
	GetChat(ctx context.Context, me, chatID int64) (chat.View, error)
	Rename(ctx context.Context, me, chatID int64, title string) (chat.View, error)
	Members(ctx context.Context, me, chatID int64) ([]chat.MemberProfile, error)
	AddMembers(ctx context.Context, me, chatID int64, userIDs []int64) ([]chat.MemberProfile, error)
	RemoveMember(ctx context.Context, me, chatID, userID int64) error
	TransferOwnership(ctx context.Context, me, chatID, newOwnerID int64) (chat.View, error)
	History(ctx context.Context, me, chatID int64, q chat.HistoryQuery) (chat.HistoryPage, error)
	Send(ctx context.Context, me int64, in chatuc.SendInput) (chat.Message, bool, error)
	MarkRead(ctx context.Context, me, chatID, messageID int64) error
	SetReaction(ctx context.Context, me, messageID int64, e chat.Emoji) (chatuc.MessageReactions, error)
	RemoveReaction(ctx context.Context, me, messageID int64) (chatuc.MessageReactions, error)
}

var _ ChatService = (*chatuc.Service)(nil)

// CallSummaries — идущие звонки для поля Chat.call (usecase call.Service):
// сводки по тем из chatIDs, где идёт звонок. Состояние в памяти, без базы.
type CallSummaries interface {
	ActiveCalls(ctx context.Context, chatIDs []int64) []call.Summary
}

// Chats — операции чатов, участников, истории, отправки, «прочитано» и
// реакций. Без сервиса (группа не подключена) все они отвечают 501, как
// заглушка.
type Chats struct {
	svc   ChatService
	calls CallSummaries
}

// NewChats создаёт группу обработчиков переписки. calls — источник Chat.call;
// nil — поле всегда null.
func NewChats(svc ChatService, calls CallSummaries) *Chats {
	return &Chats{svc: svc, calls: calls}
}

// callMap — сводки идущих звонков в чатах страницы.
func (h *Chats) callMap(ctx context.Context, views []chat.View) map[int64]call.Summary {
	if h.calls == nil || len(views) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(views))
	for _, v := range views {
		ids = append(ids, v.Chat.ID)
	}
	list := h.calls.ActiveCalls(ctx, ids)
	if len(list) == 0 {
		return nil
	}
	out := make(map[int64]call.Summary, len(list))
	for _, s := range list {
		out[s.ChatID] = s
	}
	return out
}

// chat — чат глазами me со сводкой идущего в нём звонка.
func (h *Chats) chat(ctx context.Context, v chat.View, me int64) (dto.Chat, error) {
	var summary *call.Summary
	if s, ok := h.callMap(ctx, []chat.View{v})[v.Chat.ID]; ok {
		summary = &s
	}
	return converter.Chat(v, summary, me)
}

// actor — текущий пользователь; без сервиса — 501.
func (h *Chats) actor(ctx context.Context) (int64, error) {
	if h == nil || h.svc == nil {
		return 0, ErrNotImplemented
	}
	u, err := currentUser(ctx)
	if err != nil {
		return 0, err
	}
	return u.ID, nil
}

// positiveIDs проверяет идентификаторы (minimum: 1 в контракте): strict-сервер
// схему не проверяет.
func positiveIDs(ids ...int64) error {
	for _, id := range ids {
		if id < 1 {
			return BadRequest("Идентификатор должен быть положительным.")
		}
	}
	return nil
}

// errNoBody — тело обязательно, а его нет.
var errNoBody = BadRequest("Нужно тело запроса.")

// ListChats — GET /api/chats.
func (h *Chats) ListChats(ctx context.Context, req dto.ListChatsRequestObject) (dto.ListChatsResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	limit, cursor, err := pageParams(req.Params.Limit, req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	page, err := h.svc.ListChats(ctx, me, limit, cursor)
	if err != nil {
		return nil, err
	}
	list, err := converter.ChatList(page.Items, page.NextCursor, me, h.callMap(ctx, page.Items))
	if err != nil {
		return nil, err
	}
	return dto.ListChats200JSONResponse(list), nil
}

// OpenDirectChat — POST /api/chats/direct: 200 — чат был, 201 — создан.
func (h *Chats) OpenDirectChat(ctx context.Context, req dto.OpenDirectChatRequestObject) (dto.OpenDirectChatResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, errNoBody
	}
	if err := positiveIDs(req.Body.UserId); err != nil {
		return nil, err
	}
	v, created, err := h.svc.OpenDirect(ctx, me, req.Body.UserId)
	if err != nil {
		return nil, err
	}
	out, err := h.chat(ctx, v, me)
	if err != nil {
		return nil, err
	}
	if created {
		return dto.OpenDirectChat201JSONResponse(out), nil
	}
	return dto.OpenDirectChat200JSONResponse(out), nil
}

// CreateGroupChat — POST /api/chats/group.
func (h *Chats) CreateGroupChat(ctx context.Context, req dto.CreateGroupChatRequestObject) (dto.CreateGroupChatResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, errNoBody
	}
	if err := positiveIDs(req.Body.MemberIds...); err != nil {
		return nil, err
	}
	v, err := h.svc.CreateGroup(ctx, me, req.Body.Title, req.Body.MemberIds)
	if err != nil {
		return nil, err
	}
	out, err := h.chat(ctx, v, me)
	if err != nil {
		return nil, err
	}
	return dto.CreateGroupChat201JSONResponse(out), nil
}

// GetChat — GET /api/chats/{chat_id}; не участник — 404.
func (h *Chats) GetChat(ctx context.Context, req dto.GetChatRequestObject) (dto.GetChatResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := positiveIDs(req.ChatId); err != nil {
		return nil, err
	}
	v, err := h.svc.GetChat(ctx, me, req.ChatId)
	if err != nil {
		return nil, err
	}
	out, err := h.chat(ctx, v, me)
	if err != nil {
		return nil, err
	}
	return dto.GetChat200JSONResponse(out), nil
}

// UpdateChat — PATCH /api/chats/{chat_id}: переименовать группу.
func (h *Chats) UpdateChat(ctx context.Context, req dto.UpdateChatRequestObject) (dto.UpdateChatResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, errNoBody
	}
	if err := positiveIDs(req.ChatId); err != nil {
		return nil, err
	}
	v, err := h.svc.Rename(ctx, me, req.ChatId, req.Body.Title)
	if err != nil {
		return nil, err
	}
	out, err := h.chat(ctx, v, me)
	if err != nil {
		return nil, err
	}
	return dto.UpdateChat200JSONResponse(out), nil
}

// ListMembers — GET /api/chats/{chat_id}/members.
func (h *Chats) ListMembers(ctx context.Context, req dto.ListMembersRequestObject) (dto.ListMembersResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := positiveIDs(req.ChatId); err != nil {
		return nil, err
	}
	list, err := h.svc.Members(ctx, me, req.ChatId)
	if err != nil {
		return nil, err
	}
	return dto.ListMembers200JSONResponse{Items: converter.Members(list)}, nil
}

// AddMembers — POST /api/chats/{chat_id}/members: полный список после добавления.
func (h *Chats) AddMembers(ctx context.Context, req dto.AddMembersRequestObject) (dto.AddMembersResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, errNoBody
	}
	if len(req.Body.UserIds) == 0 {
		return nil, BadRequest("Список user_ids не может быть пустым.")
	}
	if err := positiveIDs(append([]int64{req.ChatId}, req.Body.UserIds...)...); err != nil {
		return nil, err
	}
	list, err := h.svc.AddMembers(ctx, me, req.ChatId, req.Body.UserIds)
	if err != nil {
		return nil, err
	}
	return dto.AddMembers200JSONResponse{Items: converter.Members(list)}, nil
}

// RemoveMember — DELETE /api/chats/{chat_id}/members/{user_id}: удалить
// участника или (свой id) выйти.
func (h *Chats) RemoveMember(ctx context.Context, req dto.RemoveMemberRequestObject) (dto.RemoveMemberResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := positiveIDs(req.ChatId, req.UserId); err != nil {
		return nil, err
	}
	if err := h.svc.RemoveMember(ctx, me, req.ChatId, req.UserId); err != nil {
		return nil, err
	}
	return dto.RemoveMember204Response{}, nil
}

// TransferOwnership — POST /api/chats/{chat_id}/owner.
func (h *Chats) TransferOwnership(ctx context.Context, req dto.TransferOwnershipRequestObject) (dto.TransferOwnershipResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, errNoBody
	}
	if err := positiveIDs(req.ChatId, req.Body.UserId); err != nil {
		return nil, err
	}
	v, err := h.svc.TransferOwnership(ctx, me, req.ChatId, req.Body.UserId)
	if err != nil {
		return nil, err
	}
	out, err := h.chat(ctx, v, me)
	if err != nil {
		return nil, err
	}
	return dto.TransferOwnership200JSONResponse(out), nil
}
