package call_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
)

// slowMembers — участники с задержкой чтения: сводки разных операций
// получают получателей в случайном порядке.
type slowMembers struct{ fakeMembers }

func (m slowMembers) IDs(ctx context.Context, chatID int64) ([]int64, error) {
	time.Sleep(time.Duration(rand.IntN(500)) * time.Microsecond)
	return m.fakeMembers.IDs(ctx, chatID)
}

// newRaceEnv — сигнализация с настоящим хранилищем, crypto/rand и медленным
// списком участников (для конкурентных тестов).
func newRaceEnv(t *testing.T, pub realtime.Publisher) *calluc.Signaling {
	t.Helper()
	m := slowMembers{}
	svc, err := calluc.NewService(calluc.Deps{
		Rooms: memory.NewCallStore(), Chats: fakeChats{}, Members: m, Users: fakeUsers{},
	})
	if err != nil {
		t.Fatal(err)
	}
	sig, err := calluc.NewSignaling(calluc.SignalingDeps{
		Calls: svc, Events: pub, Members: m, UserChats: m, Records: &fakeRecords{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return sig
}

// Два одновременных входа: каждое соединение получает call.state раньше
// любых call.peer.* своей комнаты, а последняя сводка чата — актуальная
// (двое в звонке).
func TestSignalingConcurrentJoinsOrder(t *testing.T) {
	for range 200 {
		pub := &fakePub{}
		sig := newRaceEnv(t, pub)

		var wg sync.WaitGroup
		for _, u := range []struct {
			user int64
			conn call.ConnID
		}{{1, "c1"}, {2, "c2"}} {
			wg.Go(func() {
				if _, err := sig.Join(ctxTest, calluc.JoinRequest{ChatID: 10, UserID: u.user, Conn: u.conn}); err != nil {
					t.Errorf("Join(user %d): %v", u.user, err)
				}
			})
		}
		wg.Wait()

		log := pub.take()
		for _, conn := range []string{"c1", "c2"} {
			gotState := false
			for _, s := range log {
				if !slices.Contains(strings.Split(s.to, ","), conn) {
					continue
				}
				switch s.event.(type) {
				case call.StateView:
					gotState = true
				case call.PeerJoined, call.PeerLeft, call.PeerUpdated:
					if !gotState {
						t.Fatalf("%s got %T before call.state: %q", conn, s.event, describe(log))
					}
				}
			}
			if !gotState {
				t.Fatalf("%s got no call.state: %q", conn, describe(log))
			}
		}
		var last *call.SummaryChanged
		for _, s := range log {
			if ev, ok := s.event.(call.SummaryChanged); ok {
				last = &ev
			}
		}
		if last == nil || last.Summary == nil || last.Summary.Count() != 2 {
			t.Fatalf("last summary is stale: %q", describe(log))
		}
	}
}

// Вход и выход наперегонки: последняя сводка чата совпадает с итогом.
func TestSignalingConcurrentSummaryIsCurrent(t *testing.T) {
	for range 200 {
		pub := &fakePub{}
		sig := newRaceEnv(t, pub)
		id, err := sig.Join(ctxTest, calluc.JoinRequest{ChatID: 10, UserID: 1, Conn: "c1"})
		if err != nil {
			t.Fatal(err)
		}

		var wg sync.WaitGroup
		wg.Go(func() {
			if err := sig.Leave(ctxTest, "c1", id); err != nil {
				t.Errorf("Leave: %v", err)
			}
		})
		wg.Go(func() {
			if _, err := sig.Join(ctxTest, calluc.JoinRequest{ChatID: 10, UserID: 2, Conn: "c2"}); err != nil {
				t.Errorf("Join: %v", err)
			}
		})
		wg.Wait()

		calls, _, err := sig.UserReady(ctxTest, 2)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if len(calls) == 1 {
			want = calls[0].Count()
		}
		var last *call.SummaryChanged
		for _, s := range pub.take() {
			if ev, ok := s.event.(call.SummaryChanged); ok {
				last = &ev
			}
		}
		got := 0
		if last != nil && last.Summary != nil {
			got = last.Summary.Count()
		}
		if last == nil || got != want {
			t.Fatalf("last summary count %d, want %d", got, want)
		}
	}
}

// Остановка наперегонки со входом: вход либо отклонён (ErrUnavailable),
// либо успел и его комната закрыта остановкой — живых звонков не остаётся.
func TestSignalingShutdownRacesJoin(t *testing.T) {
	for range 200 {
		pub := &fakePub{}
		sig := newRaceEnv(t, pub)

		var wg sync.WaitGroup
		var joinErr error
		wg.Go(func() {
			_, joinErr = sig.Join(ctxTest, calluc.JoinRequest{ChatID: 10, UserID: 1, Conn: "c1"})
		})
		wg.Go(func() {
			if err := sig.Shutdown(ctxTest); err != nil {
				t.Errorf("Shutdown: %v", err)
			}
		})
		wg.Wait()

		if joinErr != nil && !errors.Is(joinErr, call.ErrUnavailable) {
			t.Fatalf("Join = %v, want nil or ErrUnavailable", joinErr)
		}
		calls, _, err := sig.UserReady(ctxTest, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(calls) != 0 {
			t.Fatalf("calls alive after Shutdown: %+v (join err %v)", calls, joinErr)
		}
	}
}

// offerPub — publisher с отказом: OfferConn отказывает, пока full.
type offerPub struct {
	fakePub
	full bool
}

func (p *offerPub) OfferConn(ctx context.Context, c realtime.ConnID, e realtime.Event) bool {
	if p.full {
		return false
	}
	p.ToConn(ctx, c, e)
	return true
}

// Очередь адресата близка к пределу: сигнал не ставится, отправитель
// получает ErrPeerOverloaded.
func TestSignalingSignalOverloaded(t *testing.T) {
	pub := &offerPub{}
	sig := newRaceEnv(t, pub)
	id, err := sig.Join(ctxTest, calluc.JoinRequest{ChatID: 10, UserID: 1, Conn: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sig.Join(ctxTest, calluc.JoinRequest{ChatID: 10, UserID: 2, Conn: "c2"}); err != nil {
		t.Fatal(err)
	}
	var target call.PeerID
	for _, s := range pub.take() {
		if st, ok := s.event.(call.StateView); ok && s.to == "c2" {
			target = st.Self
		}
	}

	if err := sig.Signal(ctxTest, "c1", id, target, call.SignalCandidate, []byte("null")); err != nil {
		t.Fatalf("Signal = %v", err)
	}
	wantSent(t, pub.take(), "c2: Signal")

	pub.full = true
	if err := sig.Signal(ctxTest, "c1", id, target, call.SignalCandidate, []byte("null")); !errors.Is(err, call.ErrPeerOverloaded) {
		t.Fatalf("Signal to overloaded peer = %v, want ErrPeerOverloaded", err)
	}
	wantSent(t, pub.take())
}
