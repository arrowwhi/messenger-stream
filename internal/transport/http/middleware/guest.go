package middleware

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
)

// GuestSessions — проверка токена гостя (usecase guest.Sessions).
type GuestSessions interface {
	AuthenticateGuest(ctx context.Context, token string) (guest.Principal, error)
}

// GuestAuth приспосабливает проверку гостевых токенов к порту
// GuestAuthenticator: id гостя — его peer_id (base64url, без двоеточия —
// годится для имени TURN). Ошибки — как есть (user.ErrUnauthorized → 401).
func GuestAuth(s GuestSessions) GuestAuthenticator { return guestAuth{s: s} }

type guestAuth struct{ s GuestSessions }

func (a guestAuth) AuthenticateGuest(ctx context.Context, token string) (Guest, error) {
	p, err := a.s.AuthenticateGuest(ctx, token)
	if err != nil {
		return Guest{}, err
	}
	return Guest{ID: string(p.Peer.ID)}, nil
}
