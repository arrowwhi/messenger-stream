package memory

import (
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
)

// Личный вызов (call.Store: Invite, Accept, Decline, Cancel, ExpireRinging,
// Ringing). Неотвеченный вызов — комната личного чата в ringing с местом
// звонящего; вызываемый места не занимает, на комнату его ведёт индекс
// ringing. Индекс чистится вместе с комнатой (closeRoom → dropRoom →
// dropRinging) и при принятии вызова.

// Invite — см. call.Store.
func (s *CallStore) Invite(in call.InviteInput) (call.JoinResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	callerID := in.Peer.UserID
	if _, ok := s.byChat[in.ChatID]; ok || s.hasUnanswered(callerID) {
		return call.JoinResult{}, call.ErrBusy
	}

	p := in.Peer
	p.IsGuest = false
	p.Reconnecting = false
	p.LostAt = time.Time{}
	p.JoinedAt = in.Now

	if s.hasUnanswered(in.CalleeID) {
		// Вызываемый занят другим вызовом: комнаты нет, текущий звонок
		// звонящего не трогается, звонящему — call.ended {busy}.
		return call.JoinResult{Result: call.Result{Events: []call.Event{call.CallEnded{
			CallID:     in.NewCallID,
			ChatID:     in.ChatID,
			Kind:       call.KindDirect,
			Reason:     call.EndBusy,
			LastUserID: callerID,
			Remaining:  []call.Peer{p},
			CallerID:   callerID,
			CalleeID:   in.CalleeID,
			Missed:     true,
			Ringing:    true,
		}}}}, nil
	}

	// Сначала — выход звонящего из другого звонка: его события идут первыми.
	events := s.leaveSeats(nil, s.oldSeats(callerID, true, p.ConnID), in.Now)

	r := &call.Room{
		ID:            in.NewCallID,
		ChatID:        in.ChatID,
		Kind:          call.KindDirect,
		State:         call.StateRinging,
		StartedAt:     in.Now,
		CallerID:      callerID,
		CalleeID:      in.CalleeID,
		RingExpiresAt: in.RingExpiresAt,
	}
	s.rooms[r.ID] = r
	s.byChat[r.ChatID] = r.ID
	s.ringing[r.CalleeID] = r.ID
	s.addPeer(r, p)
	events = append(events, call.RingStarted{
		CallID:    r.ID,
		ChatID:    r.ChatID,
		CallerID:  callerID,
		CalleeID:  r.CalleeID,
		From:      in.From,
		ExpiresAt: r.RingExpiresAt,
	})
	return s.joinResult(r, p, events), nil
}

// Accept — см. call.Store.
func (s *CallStore) Accept(callID call.ID, p call.Peer, now time.Time) (call.JoinResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, err := s.ringingRoom(callID)
	if err != nil {
		return call.JoinResult{}, err
	}
	if p.IsGuest || p.UserID != r.CalleeID {
		return call.JoinResult{}, call.ErrNotCallee
	}

	// Прежнее место вызываемого (другой звонок) освобождается первым. В самой
	// комнате вызова у него места нет, поэтому закрыть её этот уход не может;
	// проверка — на случай нарушенного инварианта.
	events := s.leaveSeats(nil, s.oldSeats(p.UserID, true, p.ConnID), now)
	if s.rooms[r.ID] != r {
		return call.JoinResult{Result: call.Result{Events: events}}, call.ErrCallEnded
	}

	r.State = call.StateActive
	r.ActiveSince = now
	s.dropRinging(r)

	p.Reconnecting = false
	p.LostAt = time.Time{}
	p.JoinedAt = now
	s.addPeer(r, p)
	events = append(events,
		call.PeerJoined{CallID: r.ID, ChatID: r.ChatID, Peer: p},
		call.CallAccepted{CallID: r.ID, ChatID: r.ChatID, CallerID: r.CallerID, CalleeID: r.CalleeID, Conn: p.ConnID},
	)
	return s.joinResult(r, p, events), nil
}

// Decline — см. call.Store.
func (s *CallStore) Decline(callID call.ID, userID int64, conn call.ConnID, now time.Time) (call.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, err := s.ringingRoom(callID)
	if err != nil {
		return call.Result{}, err
	}
	if userID != r.CalleeID {
		return call.Result{}, call.ErrNotCallee
	}
	ev := s.dropRoom(r, r.CallerID, call.EndDeclined, now)
	ev.CalleeConn = conn
	return call.Result{Events: []call.Event{ev}}, nil
}

// Cancel — см. call.Store.
func (s *CallStore) Cancel(callID call.ID, userID int64, now time.Time) (call.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, err := s.ringingRoom(callID)
	if err != nil {
		return call.Result{}, err
	}
	if userID != r.CallerID {
		return call.Result{}, call.ErrNotInCall
	}
	return call.Result{Events: s.closeRoom(nil, r, r.CallerID, call.EndCancelled, now)}, nil
}

// ExpireRinging — см. call.Store.
func (s *CallStore) ExpireRinging(now time.Time) []call.Result {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out []call.Result
	for _, id := range s.ringing {
		r := s.rooms[id]
		if r == nil || r.RingExpiresAt.After(now) {
			continue
		}
		out = append(out, call.Result{Events: s.closeRoom(nil, r, r.CallerID, call.EndNoAnswer, now)})
	}
	return out
}

// Ringing — см. call.Store.
func (s *CallStore) Ringing(userID int64) []call.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()

	id, ok := s.ringing[userID]
	if !ok {
		return nil
	}
	return []call.Snapshot{s.rooms[id].Snapshot()}
}

// --- внутреннее; вызывается под s.mu ---

// hasUnanswered сообщает, что у пользователя есть неотвеченный вызов:
// входящий (ему звонят) или исходящий (его место — в комнате ringing).
func (s *CallStore) hasUnanswered(userID int64) bool {
	if _, ok := s.ringing[userID]; ok {
		return true
	}
	key, ok := s.byUser[userID]
	return ok && s.rooms[key.callID].Ringing()
}

// ringingRoom — комната неотвеченного вызова callID; нет или вызов уже
// принят — call.ErrCallEnded.
func (s *CallStore) ringingRoom(callID call.ID) (*call.Room, error) {
	r := s.rooms[callID]
	if r == nil || !r.Ringing() {
		return nil, call.ErrCallEnded
	}
	return r, nil
}

// dropRinging убирает вызов r из индекса «кому сейчас звонят».
func (s *CallStore) dropRinging(r *call.Room) {
	if r.CalleeID != 0 && s.ringing[r.CalleeID] == r.ID {
		delete(s.ringing, r.CalleeID)
	}
}
