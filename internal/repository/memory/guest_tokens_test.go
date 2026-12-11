package memory

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
)

func guestSession(n int, callNo byte, expires time.Time) call.GuestSession {
	return call.GuestSession{
		TokenHash: sha256.Sum256([]byte(fmt.Sprintf("token-%d", n))),
		PeerID:    call.PeerID(fmt.Sprintf("guest-peer-%06d", n)),
		Name:      "Гость",
		CallID:    callID(callNo),
		CreatedAt: t0,
		ExpiresAt: expires,
	}
}

// checkTokenIndexes проверяет согласованность индексов по месту и звонку.
func checkTokenIndexes(t *testing.T, s *GuestTokenStore) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	inCalls := 0
	for id, set := range s.byCall {
		if len(set) == 0 {
			t.Errorf("empty set for call %v", id)
		}
		for h := range set {
			if gs, ok := s.byHash[h]; !ok || gs.CallID != id {
				t.Errorf("call %v: stale hash", id)
			}
		}
		inCalls += len(set)
	}
	for peer, h := range s.byPeer {
		if gs, ok := s.byHash[h]; !ok || gs.PeerID != peer {
			t.Errorf("peer %s: stale hash", peer)
		}
	}
	if len(s.byPeer) != len(s.byHash) || inCalls != len(s.byHash) {
		t.Errorf("indexes: byHash %d, byPeer %d, byCall %d", len(s.byHash), len(s.byPeer), inCalls)
	}
}

func TestGuestTokensIssueLookupRevoke(t *testing.T) {
	s := NewGuestTokenStore()
	exp := t0.Add(24 * time.Hour)
	a, b := guestSession(1, 1, exp), guestSession(2, 1, exp)
	for _, gs := range []call.GuestSession{a, b} {
		if err := s.Issue(gs); err != nil {
			t.Fatal(err)
		}
	}
	// Повтор хеша или места — отказ без изменений.
	dupPeer := guestSession(3, 2, exp)
	dupPeer.PeerID = a.PeerID
	for _, gs := range []call.GuestSession{a, dupPeer} {
		if err := s.Issue(gs); !errors.Is(err, call.ErrGuestTokenExists) {
			t.Errorf("duplicate issue: %v", err)
		}
	}
	if s.Len() != 2 {
		t.Fatalf("Len = %d, want 2", s.Len())
	}

	got, ok := s.Lookup(a.TokenHash)
	if !ok || got != a {
		t.Fatalf("Lookup = %+v, %v", got, ok)
	}
	if _, ok := s.Lookup(sha256.Sum256([]byte("unknown"))); ok {
		t.Error("unknown token found")
	}

	if !s.Revoke(a.TokenHash) || s.Revoke(a.TokenHash) {
		t.Error("Revoke must succeed once")
	}
	if _, ok := s.Lookup(a.TokenHash); ok {
		t.Error("revoked token found")
	}
	if !s.RevokePeer(b.PeerID) || s.RevokePeer(b.PeerID) {
		t.Error("RevokePeer must succeed once")
	}
	// Место освободилось — его можно выдать снова.
	if err := s.Issue(dupPeer); err != nil {
		t.Errorf("issue after revoke: %v", err)
	}
	checkTokenIndexes(t, s)
}

func TestGuestTokensRevokeCallAndExpire(t *testing.T) {
	s := NewGuestTokenStore()
	for i := range 3 {
		if err := s.Issue(guestSession(i, 1, t0.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Issue(guestSession(10, 2, t0.Add(time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := s.Issue(guestSession(11, 2, t0.Add(2*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if ids := s.CallIDs(); len(ids) != 2 {
		t.Errorf("CallIDs = %v", ids)
	}

	if n := s.RevokeCall(callID(1)); n != 3 {
		t.Errorf("RevokeCall = %d, want 3", n)
	}
	if n := s.RevokeCall(callID(1)); n != 0 {
		t.Errorf("repeated RevokeCall = %d", n)
	}
	// Срок — граница включительно: истёкший в момент now удаляется.
	if n := s.DeleteExpired(t0.Add(time.Minute - time.Nanosecond)); n != 0 {
		t.Errorf("DeleteExpired before expiry = %d", n)
	}
	if n := s.DeleteExpired(t0.Add(time.Minute)); n != 1 {
		t.Errorf("DeleteExpired = %d, want 1", n)
	}
	if s.Len() != 1 {
		t.Errorf("Len = %d, want 1", s.Len())
	}
	if ids := s.CallIDs(); len(ids) != 1 || ids[0] != callID(2) {
		t.Errorf("CallIDs = %v", ids)
	}
	checkTokenIndexes(t, s)
}

// Выдача, проверка, отзыв и уборка одновременно (запускать с -race).
func TestRaceGuestTokens(t *testing.T) {
	s := NewGuestTokenStore()
	var wg sync.WaitGroup
	for w := range 8 {
		wg.Go(func() {
			for i := range 200 {
				n := w*1000 + i
				gs := guestSession(n, byte(n%3), t0.Add(time.Duration(i%5)*time.Minute))
				if err := s.Issue(gs); err != nil {
					t.Errorf("Issue: %v", err)
					return
				}
				s.Lookup(gs.TokenHash)
				switch i % 4 {
				case 0:
					s.Revoke(gs.TokenHash)
				case 1:
					s.RevokePeer(gs.PeerID)
				}
			}
		})
	}
	wg.Go(func() {
		for i := range 100 {
			s.DeleteExpired(t0.Add(time.Duration(i%5) * time.Minute))
			s.RevokeCall(callID(byte(i % 3)))
			_ = s.CallIDs()
		}
	})
	wg.Wait()
	checkTokenIndexes(t, s)
}
