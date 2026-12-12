package ws

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
)

// GuestSessions — проверка токена гостя (usecase guest.Sessions).
type GuestSessions interface {
	AuthenticateGuest(ctx context.Context, token string) (guest.Principal, error)
}

// GuestAuth приспосабливает проверку гостевых токенов к порту хаба
// GuestAuthenticator. Ошибки — как есть (user.ErrUnauthorized → 4401).
func GuestAuth(s GuestSessions) GuestAuthenticator { return guestAuth{s: s} }

type guestAuth struct{ s GuestSessions }

func (a guestAuth) AuthenticateGuest(ctx context.Context, token string) (GuestPrincipal, error) {
	p, err := a.s.AuthenticateGuest(ctx, token)
	if err != nil {
		return GuestPrincipal{}, err
	}
	return GuestPrincipal{Peer: p.Peer, Call: p.Call}, nil
}
