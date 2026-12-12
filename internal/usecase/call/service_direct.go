package call

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

// Личный вызов (api/PROTOCOL.md §4): call.invite, call.accept, call.decline,
// call.cancel, таймаут вызова и ready.ringing. Чтения из базы — в prepare*
// (сигнализация выполняет их вне своей блокировки), операции над комнатами —
// в хранилище.

// InviteRequest — вызов собеседника в личном чате ChatID с соединения Conn.
type InviteRequest struct {
	ChatID, UserID int64
	Conn           call.ConnID
}

// AcceptRequest — принятие вызова CallID вызываемым UserID с соединения Conn.
type AcceptRequest struct {
	CallID call.ID
	UserID int64
	Conn   call.ConnID
}

// Invite — личный вызов (без рассылки; её делает Signaling.Invite).
func (s *Service) Invite(ctx context.Context, req InviteRequest) (call.JoinResult, error) {
	in, err := s.prepareInvite(ctx, req)
	if err != nil {
		return call.JoinResult{}, err
	}
	return s.rooms.Invite(in)
}

// prepareInvite — часть Invite до хранилища: чат должен существовать, а
// звонящий — быть его участником (ошибки chat.ErrChatNotFound,
// chat.ErrNotMember пробрасываются как есть); чат — личный (иначе
// call.ErrNotDirect), вызываемый — собеседник. Профиль звонящего — для имени
// места и call.ring. Срок вызова — RingTimeout от текущего момента.
func (s *Service) prepareInvite(ctx context.Context, req InviteRequest) (call.InviteInput, error) {
	c, err := s.chats.Get(ctx, req.ChatID)
	if err != nil {
		return call.InviteInput{}, err
	}
	if _, err := s.members.Get(ctx, req.ChatID, req.UserID); err != nil {
		return call.InviteInput{}, err
	}
	if c.Type != chat.TypeDirect {
		return call.InviteInput{}, call.ErrNotDirect
	}
	callee := c.PeerOf(req.UserID)
	if callee == 0 || callee == req.UserID {
		return call.InviteInput{}, call.ErrNotDirect
	}
	u, err := s.users.ByID(ctx, req.UserID)
	if err != nil {
		return call.InviteInput{}, err
	}
	peerID, err := s.newPeerID()
	if err != nil {
		return call.InviteInput{}, err
	}
	callID, err := s.newCallID()
	if err != nil {
		return call.InviteInput{}, err
	}
	now := s.now()
	return call.InviteInput{
		ChatID:   req.ChatID,
		CalleeID: callee,
		Peer: call.Peer{
			ID: peerID, ConnID: req.Conn, UserID: u.ID, Name: u.Name, MicAvailable: true,
		},
		From:          u,
		Now:           now,
		RingExpiresAt: now.Add(s.ring),
		NewCallID:     callID,
	}, nil
}

// invitePrepared — вторая часть Invite: только хранилище.
func (s *Service) invitePrepared(in call.InviteInput) (call.JoinResult, error) {
	return s.rooms.Invite(in)
}

// Accept — принятие вызова (без рассылки).
func (s *Service) Accept(ctx context.Context, req AcceptRequest) (call.JoinResult, error) {
	p, err := s.prepareAccept(ctx, req)
	if err != nil {
		return call.JoinResult{}, err
	}
	return s.acceptPrepared(req.CallID, p)
}

// prepareAccept — место вызываемого: имя из профиля, новый peer_id.
// Вызываемый ли это и звонит ли ещё вызов, проверяет хранилище.
func (s *Service) prepareAccept(ctx context.Context, req AcceptRequest) (call.Peer, error) {
	u, err := s.users.ByID(ctx, req.UserID)
	if err != nil {
		return call.Peer{}, err
	}
	peerID, err := s.newPeerID()
	if err != nil {
		return call.Peer{}, err
	}
	return call.Peer{ID: peerID, ConnID: req.Conn, UserID: u.ID, Name: u.Name, MicAvailable: true}, nil
}

// acceptPrepared — вторая часть Accept: только хранилище.
func (s *Service) acceptPrepared(callID call.ID, p call.Peer) (call.JoinResult, error) {
	return s.rooms.Accept(callID, p, s.now())
}

// Decline — отклонение вызова вызываемым с соединения conn.
func (s *Service) Decline(_ context.Context, conn call.ConnID, userID int64, callID call.ID) (call.Result, error) {
	return s.rooms.Decline(callID, userID, conn, s.now())
}

// Cancel — отмена вызова звонящим.
func (s *Service) Cancel(_ context.Context, userID int64, callID call.ID) (call.Result, error) {
	return s.rooms.Cancel(callID, userID, s.now())
}

// ExpireRinging закрывает вызовы, не принятые за RingTimeout (no_answer).
// Вызывается периодически владельцем таймера (Signaling.Sweep).
func (s *Service) ExpireRinging(_ context.Context) []call.Result {
	return s.rooms.ExpireRinging(s.now())
}

// Ringing — вызовы, которые сейчас звонят пользователю (ready.ringing), с
// профилем звонящего.
func (s *Service) Ringing(ctx context.Context, userID int64) ([]call.RingStarted, error) {
	snaps := s.rooms.Ringing(userID)
	if len(snaps) == 0 {
		return nil, nil
	}
	out := make([]call.RingStarted, 0, len(snaps))
	for _, snap := range snaps {
		from, err := s.users.ByID(ctx, snap.CallerID)
		if err != nil {
			return nil, err
		}
		out = append(out, call.RingStarted{
			CallID:    snap.ID,
			ChatID:    snap.ChatID,
			CallerID:  snap.CallerID,
			CalleeID:  snap.CalleeID,
			From:      from,
			ExpiresAt: snap.RingExpiresAt,
		})
	}
	return out, nil
}
