package memory

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
)

// Шесть разных пользователей входят одновременно: ровно пять мест.
func TestRaceSixJoins(t *testing.T) {
	s := NewCallStore()
	var ok, full atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range call.Capacity + 1 {
		wg.Go(func() {
			<-start
			_, err := joinUser(s, groupA, int64(i+1), fmt.Sprintf("c%d", i), t0)
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, call.ErrRoomFull):
				full.Add(1)
			default:
				t.Errorf("Join: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()
	if ok.Load() != call.Capacity || full.Load() != 1 {
		t.Errorf("ok %d, full %d; want %d and 1", ok.Load(), full.Load(), call.Capacity)
	}
	if snap, _ := s.SnapshotByChat(groupA); len(snap.Peers) != call.Capacity {
		t.Errorf("room has %d peers", len(snap.Peers))
	}
	checkIndexes(t, s)
}

// Двое одновременно начинают показ: экран получает ровно один.
func TestRaceStartScreen(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "c1")
	mustJoin(t, s, groupA, 2, "c2")
	var ok, busy atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, conn := range []call.ConnID{"c1", "c2"} {
		wg.Go(func() {
			<-start
			_, err := s.StartScreen(conn, callID(1))
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, call.ErrScreenBusy):
				busy.Add(1)
			default:
				t.Errorf("StartScreen: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()
	if ok.Load() != 1 || busy.Load() != 1 {
		t.Errorf("ok %d, busy %d", ok.Load(), busy.Load())
	}
}

// Один пользователь входит и выходит с двух соединений параллельно: у него не
// больше одного места, индексы согласованы, пустая комната удалена.
func TestRaceJoinLeaveTwoConnections(t *testing.T) {
	s := NewCallStore()
	var wg sync.WaitGroup
	for _, conn := range []string{"tab1", "tab2"} {
		wg.Go(func() {
			for range 200 {
				res, err := joinUser(s, groupA, 1, conn, t0)
				if err != nil {
					t.Errorf("Join: %v", err)
					return
				}
				if _, err := s.Leave(call.ConnID(conn), res.Room.ID, t0); err != nil &&
					!errors.Is(err, call.ErrNotInCall) && !errors.Is(err, call.ErrCallNotFound) {
					t.Errorf("Leave: %v", err)
					return
				}
			}
		})
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 200 {
			if snap, ok := s.SnapshotByChat(groupA); ok && len(snap.Peers) != 1 {
				t.Errorf("room has %d peers of one user", len(snap.Peers))
				return
			}
		}
	}()
	wg.Wait()
	checkIndexes(t, s)
	for _, conn := range []call.ConnID{"tab1", "tab2"} {
		if seat, ok := s.Seat(conn); ok {
			if _, err := s.Leave(conn, seat.CallID, t0); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(s.rooms) != 0 || len(s.byChat) != 0 || len(s.byConn) != 0 || len(s.byUser) != 0 {
		t.Errorf("leak after everyone left: rooms %d, byChat %d, byConn %d, byUser %d",
			len(s.rooms), len(s.byChat), len(s.byConn), len(s.byUser))
	}
}

// Обрыв и повторный вход того же пользователя параллельно.
func TestRaceConnectionLostAndJoin(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 2, "other")
	for i := range 100 {
		old := fmt.Sprintf("old%d", i)
		fresh := fmt.Sprintf("new%d", i)
		mustJoin(t, s, groupA, 1, old)
		var wg sync.WaitGroup
		wg.Go(func() { s.ConnectionLost(call.ConnID(old), t0) })
		wg.Go(func() {
			if _, err := joinUser(s, groupA, 1, fresh, t0); err != nil {
				t.Errorf("Join: %v", err)
			}
		})
		wg.Wait()

		// Новое соединение всегда на месте и на связи, старого нет.
		seat, ok := s.Seat(call.ConnID(fresh))
		if !ok || seat.Peer.Reconnecting {
			t.Fatalf("iteration %d: fresh seat %+v, %v", i, seat, ok)
		}
		if _, ok := s.Seat(call.ConnID(old)); ok {
			t.Fatalf("iteration %d: old connection still seated", i)
		}
		checkIndexes(t, s)
	}
	if snap, _ := s.SnapshotByChat(groupA); len(snap.Peers) != 2 {
		t.Errorf("room peers = %+v", snap.Peers)
	}
}
