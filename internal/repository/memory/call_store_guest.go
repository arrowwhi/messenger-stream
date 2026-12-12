package memory

import "github.com/arrowwhi/messenger-stream/internal/domain/call"

// Гостевые ссылки комнат (порт call.GuestRooms). Ссылка хранится в самой
// комнате (Room.GuestLink), индекс byLink ведёт от токена к комнате; оба
// чистятся при отзыве и при закрытии комнаты (closeRoom → dropGuestLink).

var _ call.GuestRooms = (*CallStore)(nil)

// CreateGuestLink — см. call.GuestRooms.
func (s *CallStore) CreateGuestLink(chatID, userID int64, link call.GuestLink) (call.Snapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, err := s.userRoom(chatID, userID)
	if err != nil {
		return call.Snapshot{}, false, err
	}
	if r.Kind != call.KindGroup {
		return call.Snapshot{}, false, call.ErrGroupOnly
	}
	if r.State != call.StateActive {
		return call.Snapshot{}, false, call.ErrCallNotActive
	}
	if r.GuestLink != nil {
		return r.Snapshot(), false, nil
	}
	if _, taken := s.byLink[link.Token]; taken || link.Token == "" {
		return call.Snapshot{}, false, call.ErrGuestTokenExists
	}
	link.CallID = r.ID
	r.GuestLink = &link
	if s.byLink == nil {
		s.byLink = make(map[string]call.ID)
	}
	s.byLink[link.Token] = r.ID
	return r.Snapshot(), true, nil
}

// RevokeGuestLink — см. call.GuestRooms.
func (s *CallStore) RevokeGuestLink(chatID, userID int64) (call.Snapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, err := s.userRoom(chatID, userID)
	if err != nil {
		return call.Snapshot{}, false, err
	}
	revoked := s.dropGuestLink(r)
	return r.Snapshot(), revoked, nil
}

// SnapshotByGuestLink — см. call.GuestRooms.
func (s *CallStore) SnapshotByGuestLink(token string) (call.Snapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id, ok := s.byLink[token]
	if !ok {
		return call.Snapshot{}, false
	}
	r := s.rooms[id]
	if r == nil || r.GuestLink == nil || r.GuestLink.Token != token {
		return call.Snapshot{}, false
	}
	return r.Snapshot(), true
}

// --- внутреннее; вызывается под s.mu ---

// userRoom — комната чата, в которой у пользователя есть место; иначе
// call.ErrNotInCall.
func (s *CallStore) userRoom(chatID, userID int64) (*call.Room, error) {
	id, ok := s.byChat[chatID]
	if !ok {
		return nil, call.ErrNotInCall
	}
	r := s.rooms[id]
	if _, ok := r.PeerByUser(userID); !ok {
		return nil, call.ErrNotInCall
	}
	return r, nil
}

// dropGuestLink снимает ссылку комнаты и убирает её из индекса; false —
// ссылки не было.
func (s *CallStore) dropGuestLink(r *call.Room) bool {
	if r.GuestLink == nil {
		return false
	}
	if s.byLink[r.GuestLink.Token] == r.ID {
		delete(s.byLink, r.GuestLink.Token)
	}
	r.GuestLink = nil
	return true
}
