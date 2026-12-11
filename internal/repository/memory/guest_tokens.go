package memory

import (
	"sync"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
)

// GuestTokenStore — сессии гостей в памяти процесса (порт call.GuestTokenStore):
// SHA-256 токена → сессия, с индексами по месту и по звонку. Сам токен не
// хранится. Все операции — под одним мьютексом; наружу отдаются копии.
//
// Память — около 250 байт на сессию; сессии живут не дольше срока токена и
// звонка (уборку вызывает usecase guest).
type GuestTokenStore struct {
	mu     sync.Mutex
	byHash map[[32]byte]call.GuestSession
	byPeer map[call.PeerID][32]byte
	byCall map[call.ID]map[[32]byte]struct{}
}

var _ call.GuestTokenStore = (*GuestTokenStore)(nil)

// NewGuestTokenStore создаёт пустое хранилище.
func NewGuestTokenStore() *GuestTokenStore {
	return &GuestTokenStore{
		byHash: make(map[[32]byte]call.GuestSession),
		byPeer: make(map[call.PeerID][32]byte),
		byCall: make(map[call.ID]map[[32]byte]struct{}),
	}
}

// Issue — см. call.GuestTokenStore.
func (s *GuestTokenStore) Issue(gs call.GuestSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.byHash[gs.TokenHash]; ok {
		return call.ErrGuestTokenExists
	}
	if _, ok := s.byPeer[gs.PeerID]; ok {
		return call.ErrGuestTokenExists
	}
	s.byHash[gs.TokenHash] = gs
	s.byPeer[gs.PeerID] = gs.TokenHash
	set := s.byCall[gs.CallID]
	if set == nil {
		set = make(map[[32]byte]struct{})
		s.byCall[gs.CallID] = set
	}
	set[gs.TokenHash] = struct{}{}
	return nil
}

// Lookup — см. call.GuestTokenStore.
func (s *GuestTokenStore) Lookup(hash [32]byte) (call.GuestSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	gs, ok := s.byHash[hash]
	return gs, ok
}

// Revoke — см. call.GuestTokenStore.
func (s *GuestTokenStore) Revoke(hash [32]byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.remove(hash)
}

// RevokePeer — см. call.GuestTokenStore.
func (s *GuestTokenStore) RevokePeer(peer call.PeerID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	hash, ok := s.byPeer[peer]
	if !ok {
		return false
	}
	return s.remove(hash)
}

// RevokeCall — см. call.GuestTokenStore.
func (s *GuestTokenStore) RevokeCall(callID call.ID) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	n := 0
	for hash := range s.byCall[callID] {
		if s.remove(hash) {
			n++
		}
	}
	return n
}

// DeleteExpired — см. call.GuestTokenStore.
func (s *GuestTokenStore) DeleteExpired(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	n := 0
	for hash, gs := range s.byHash {
		if !gs.ExpiresAt.After(now) && s.remove(hash) {
			n++
		}
	}
	return n
}

// CallIDs — см. call.GuestTokenStore.
func (s *GuestTokenStore) CallIDs() []call.ID {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]call.ID, 0, len(s.byCall))
	for id := range s.byCall {
		out = append(out, id)
	}
	return out
}

// Len — число сессий (для тестов и замеров).
func (s *GuestTokenStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.byHash)
}

// remove удаляет сессию из всех индексов; вызывается под s.mu.
func (s *GuestTokenStore) remove(hash [32]byte) bool {
	gs, ok := s.byHash[hash]
	if !ok {
		return false
	}
	delete(s.byHash, hash)
	if s.byPeer[gs.PeerID] == hash {
		delete(s.byPeer, gs.PeerID)
	}
	if set := s.byCall[gs.CallID]; set != nil {
		delete(set, hash)
		if len(set) == 0 {
			delete(s.byCall, gs.CallID)
		}
	}
	return true
}
