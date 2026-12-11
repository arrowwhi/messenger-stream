package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// InvitePage — страница своих инвайтов. NextCursor пуст, если дальше ничего нет.
type InvitePage struct {
	Items      []user.InviteWithUser
	NextCursor string
}

// CreateInvite создаёт одноразовый инвайт со случайным кодом. Лимит активных
// инвайтов (user.MaxActiveInvites) атомарно проверяет хранилище —
// user.ErrInviteLimit.
func (s *Service) CreateInvite(ctx context.Context, userID int64) (user.Invite, error) {
	code, err := s.random(inviteCodeBytes)
	if err != nil {
		return user.Invite{}, fmt.Errorf("create invite: %w", err)
	}
	inv, err := s.invites.Create(ctx, userID, code)
	if err != nil {
		return user.Invite{}, fmt.Errorf("create invite: %w", err)
	}
	return inv, nil
}

// ListInvites — свои активные и использованные инвайты, новые первыми;
// отозванные не показываются.
func (s *Service) ListInvites(ctx context.Context, userID int64, limit int, cur string) (InvitePage, error) {
	c, _, err := decodeCursor(cur, cursorInvites)
	if err != nil {
		return InvitePage{}, err
	}
	limit = pageLimit(limit)

	items, err := s.invites.ListByCreator(ctx, userID, c.ID, limit+1)
	if err != nil {
		return InvitePage{}, fmt.Errorf("list invites: %w", err)
	}

	page := InvitePage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		page.NextCursor = encodeCursor(cursor{Kind: cursorInvites, ID: page.Items[limit-1].Invite.ID})
	}
	return page, nil
}

// RevokeInvite отзывает свой активный инвайт. Чужой, несуществующий или уже
// отозванный — user.ErrNotFound; использованный — user.ErrInviteUsed.
func (s *Service) RevokeInvite(ctx context.Context, userID, inviteID int64) error {
	if inviteID <= 0 {
		return user.ErrNotFound
	}
	if err := s.invites.Revoke(ctx, inviteID, userID, s.now()); err != nil {
		return fmt.Errorf("revoke invite: %w", err)
	}
	return nil
}

// InvitePreview возвращает имя пригласившего для экрана регистрации.
// Использованный, отозванный и несуществующий инвайт — user.ErrInviteInvalid.
func (s *Service) InvitePreview(ctx context.Context, code string) (inviterName string, err error) {
	inv, err := s.activeInvite(ctx, code)
	if err != nil {
		return "", err
	}
	inviter, err := s.users.ByID(ctx, inv.CreatedBy)
	switch {
	case errors.Is(err, user.ErrNotFound):
		return "", user.ErrInviteInvalid
	case err != nil:
		return "", fmt.Errorf("invite preview: %w", err)
	}
	return inviter.Name, nil
}
