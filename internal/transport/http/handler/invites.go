package handler

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// InviteService — сценарии инвайтов (usecase auth.Service).
type InviteService interface {
	CreateInvite(ctx context.Context, userID int64) (user.Invite, error)
	ListInvites(ctx context.Context, userID int64, limit int, cursor string) (auth.InvitePage, error)
	RevokeInvite(ctx context.Context, userID, inviteID int64) error
	InvitePreview(ctx context.Context, code string) (inviterName string, err error)
}

// Invites — операции listInvites, createInvite, getInvitePreview, revokeInvite.
type Invites struct {
	svc    InviteService
	limits AuthLimiter
}

// NewInvites создаёт группу обработчиков инвайтов. limits nil — без лимитов
// частоты.
func NewInvites(svc InviteService, limits AuthLimiter) *Invites {
	return &Invites{svc: svc, limits: orNoLimits(limits)}
}

// ListInvites — GET /api/invites: свои активные и использованные, новые первыми.
func (h *Invites) ListInvites(ctx context.Context, req dto.ListInvitesRequestObject) (dto.ListInvitesResponseObject, error) {
	me, err := currentUser(ctx)
	if err != nil {
		return nil, err
	}
	limit, cursor, err := pageParams(req.Params.Limit, req.Params.Cursor)
	if err != nil {
		return nil, err
	}
	page, err := h.svc.ListInvites(ctx, me.ID, limit, cursor)
	if err != nil {
		return nil, err
	}
	list, err := converter.InviteList(page.Items, page.NextCursor)
	if err != nil {
		return nil, err
	}
	return dto.ListInvites200JSONResponse(list), nil
}

// CreateInvite — POST /api/invites.
func (h *Invites) CreateInvite(ctx context.Context, _ dto.CreateInviteRequestObject) (dto.CreateInviteResponseObject, error) {
	me, err := currentUser(ctx)
	if err != nil {
		return nil, err
	}
	inv, err := h.svc.CreateInvite(ctx, me.ID)
	if err != nil {
		return nil, err
	}
	out, err := converter.Invite(inv, nil)
	if err != nil {
		return nil, err
	}
	return dto.CreateInvite201JSONResponse(out), nil
}

// GetInvitePreview — GET /api/invites/by-code/{code}: публичная, имя
// пригласившего. Перебор кодов ограничен по адресу (AuthLimiter): 429 до
// проверки кода, недействительный код — неудача.
func (h *Invites) GetInvitePreview(ctx context.Context, req dto.GetInvitePreviewRequestObject) (dto.GetInvitePreviewResponseObject, error) {
	if err := h.limits.InviteAllowed(ctx); err != nil {
		return nil, err
	}
	name, err := h.svc.InvitePreview(ctx, req.Code)
	if err != nil {
		if isInviteFailure(err) {
			h.limits.InviteFailed(ctx)
		}
		return nil, err
	}
	return dto.GetInvitePreview200JSONResponse{InviterName: name}, nil
}

// RevokeInvite — DELETE /api/invites/{invite_id}.
func (h *Invites) RevokeInvite(ctx context.Context, req dto.RevokeInviteRequestObject) (dto.RevokeInviteResponseObject, error) {
	me, err := currentUser(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.svc.RevokeInvite(ctx, me.ID, req.InviteId); err != nil {
		return nil, err
	}
	return dto.RevokeInvite204Response{}, nil
}
