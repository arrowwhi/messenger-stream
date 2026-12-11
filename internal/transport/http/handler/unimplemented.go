package handler

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
)

// Unimplemented — заглушка всех операций dto.StrictServerInterface: каждая
// возвращает ErrNotImplemented, и клиент получает 501 в едином формате ошибок.
// API встраивает её на втором уровне, поэтому реализованные группы
// обработчиков перекрывают эти методы (см. api.go). При добавлении операций в
// контракт (make gen) сюда добавляются их заглушки — иначе не соберётся
// проверка в api.go.
type Unimplemented struct{}

var _ dto.StrictServerInterface = Unimplemented{}

func (Unimplemented) Login(context.Context, dto.LoginRequestObject) (dto.LoginResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) Logout(context.Context, dto.LogoutRequestObject) (dto.LogoutResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) Register(context.Context, dto.RegisterRequestObject) (dto.RegisterResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) GetIceServers(context.Context, dto.GetIceServersRequestObject) (dto.GetIceServersResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) ListChats(context.Context, dto.ListChatsRequestObject) (dto.ListChatsResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) OpenDirectChat(context.Context, dto.OpenDirectChatRequestObject) (dto.OpenDirectChatResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) CreateGroupChat(context.Context, dto.CreateGroupChatRequestObject) (dto.CreateGroupChatResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) GetChat(context.Context, dto.GetChatRequestObject) (dto.GetChatResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) UpdateChat(context.Context, dto.UpdateChatRequestObject) (dto.UpdateChatResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) RevokeGuestLink(context.Context, dto.RevokeGuestLinkRequestObject) (dto.RevokeGuestLinkResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) GetGuestLink(context.Context, dto.GetGuestLinkRequestObject) (dto.GetGuestLinkResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) CreateGuestLink(context.Context, dto.CreateGuestLinkRequestObject) (dto.CreateGuestLinkResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) ListMembers(context.Context, dto.ListMembersRequestObject) (dto.ListMembersResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) AddMembers(context.Context, dto.AddMembersRequestObject) (dto.AddMembersResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) RemoveMember(context.Context, dto.RemoveMemberRequestObject) (dto.RemoveMemberResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) ListMessages(context.Context, dto.ListMessagesRequestObject) (dto.ListMessagesResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) SendMessage(context.Context, dto.SendMessageRequestObject) (dto.SendMessageResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) TransferOwnership(context.Context, dto.TransferOwnershipRequestObject) (dto.TransferOwnershipResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) MarkRead(context.Context, dto.MarkReadRequestObject) (dto.MarkReadResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) GetGuestLinkPreview(context.Context, dto.GetGuestLinkPreviewRequestObject) (dto.GetGuestLinkPreviewResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) CreateGuestSession(context.Context, dto.CreateGuestSessionRequestObject) (dto.CreateGuestSessionResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) ListInvites(context.Context, dto.ListInvitesRequestObject) (dto.ListInvitesResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) CreateInvite(context.Context, dto.CreateInviteRequestObject) (dto.CreateInviteResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) GetInvitePreview(context.Context, dto.GetInvitePreviewRequestObject) (dto.GetInvitePreviewResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) RevokeInvite(context.Context, dto.RevokeInviteRequestObject) (dto.RevokeInviteResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) GetMe(context.Context, dto.GetMeRequestObject) (dto.GetMeResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) UpdateMe(context.Context, dto.UpdateMeRequestObject) (dto.UpdateMeResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) RemoveReaction(context.Context, dto.RemoveReactionRequestObject) (dto.RemoveReactionResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) SetReaction(context.Context, dto.SetReactionRequestObject) (dto.SetReactionResponseObject, error) {
	return nil, ErrNotImplemented
}

func (Unimplemented) SearchUsers(context.Context, dto.SearchUsersRequestObject) (dto.SearchUsersResponseObject, error) {
	return nil, ErrNotImplemented
}
