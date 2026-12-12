package handler

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
)

// GuestLinkService — гостевая ссылка звонка для пользователя в звонке
// (usecase guest.Service).
type GuestLinkService interface {
	GetLink(ctx context.Context, chatID, userID int64) (guest.Link, error)
	CreateLink(ctx context.Context, chatID, userID int64) (guest.Link, bool, error)
	RevokeLink(ctx context.Context, chatID, userID int64) error
}

// GuestService — страница входа гостя и выдача гостевой сессии (usecase
// guest.Service).
type GuestService interface {
	Preview(ctx context.Context, linkToken string) (guest.Preview, error)
	CreateSession(ctx context.Context, linkToken, name string) (guest.Session, error)
}

var (
	_ GuestLinkService = (*guest.Service)(nil)
	_ GuestService     = (*guest.Service)(nil)
)

// GuestLinks — операции гостевой ссылки звонка (getGuestLink, createGuestLink,
// revokeGuestLink). Без сервиса — 501.
type GuestLinks struct {
	svc GuestLinkService
}

// NewGuestLinks создаёт группу обработчиков гостевой ссылки.
func NewGuestLinks(svc GuestLinkService) *GuestLinks {
	return &GuestLinks{svc: svc}
}

// actor — текущий пользователь и проверенный chat_id; без сервиса — 501.
func (h *GuestLinks) actor(ctx context.Context, chatID int64) (int64, error) {
	if h == nil || h.svc == nil {
		return 0, ErrNotImplemented
	}
	u, err := currentUser(ctx)
	if err != nil {
		return 0, err
	}
	if err := positiveIDs(chatID); err != nil {
		return 0, err
	}
	return u.ID, nil
}

// GetGuestLink — GET /api/chats/{chat_id}/call/guest-link.
func (h *GuestLinks) GetGuestLink(ctx context.Context, req dto.GetGuestLinkRequestObject) (dto.GetGuestLinkResponseObject, error) {
	me, err := h.actor(ctx, req.ChatId)
	if err != nil {
		return nil, err
	}
	l, err := h.svc.GetLink(ctx, req.ChatId, me)
	if err != nil {
		return nil, err
	}
	return dto.GetGuestLink200JSONResponse(converter.GuestLinkFull(l)), nil
}

// CreateGuestLink — POST /api/chats/{chat_id}/call/guest-link: новая ссылка —
// 201, уже была — 200 с той же.
func (h *GuestLinks) CreateGuestLink(ctx context.Context, req dto.CreateGuestLinkRequestObject) (dto.CreateGuestLinkResponseObject, error) {
	me, err := h.actor(ctx, req.ChatId)
	if err != nil {
		return nil, err
	}
	l, created, err := h.svc.CreateLink(ctx, req.ChatId, me)
	if err != nil {
		return nil, err
	}
	if created {
		return dto.CreateGuestLink201JSONResponse(converter.GuestLinkFull(l)), nil
	}
	return dto.CreateGuestLink200JSONResponse(converter.GuestLinkFull(l)), nil
}

// RevokeGuestLink — DELETE /api/chats/{chat_id}/call/guest-link (идемпотентно).
func (h *GuestLinks) RevokeGuestLink(ctx context.Context, req dto.RevokeGuestLinkRequestObject) (dto.RevokeGuestLinkResponseObject, error) {
	me, err := h.actor(ctx, req.ChatId)
	if err != nil {
		return nil, err
	}
	if err := h.svc.RevokeLink(ctx, req.ChatId, me); err != nil {
		return nil, err
	}
	return dto.RevokeGuestLink204Response{}, nil
}

// Guests — публичные операции гостя (getGuestLinkPreview, createGuestSession).
// Без сервиса — 501.
type Guests struct {
	svc GuestService
}

// NewGuests создаёт группу обработчиков гостя.
func NewGuests(svc GuestService) *Guests {
	return &Guests{svc: svc}
}

// GetGuestLinkPreview — GET /api/guest/{token}.
func (h *Guests) GetGuestLinkPreview(ctx context.Context, req dto.GetGuestLinkPreviewRequestObject) (dto.GetGuestLinkPreviewResponseObject, error) {
	if h == nil || h.svc == nil {
		return nil, ErrNotImplemented
	}
	p, err := h.svc.Preview(ctx, req.Token)
	if err != nil {
		return nil, err
	}
	return dto.GetGuestLinkPreview200JSONResponse(converter.GuestLinkPreview(p)), nil
}

// CreateGuestSession — POST /api/guest/{token}/session: 201 с токеном гостя.
func (h *Guests) CreateGuestSession(ctx context.Context, req dto.CreateGuestSessionRequestObject) (dto.CreateGuestSessionResponseObject, error) {
	if h == nil || h.svc == nil {
		return nil, ErrNotImplemented
	}
	if req.Body == nil {
		return nil, errNoBody
	}
	s, err := h.svc.CreateSession(ctx, req.Token, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return dto.CreateGuestSession201JSONResponse(converter.GuestSession(s)), nil
}
