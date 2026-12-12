package memory

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
)

func testLink(token string) call.GuestLink {
	return call.GuestLink{Token: token, CreatedBy: 1, CreatedAt: t0}
}

// checkLinks проверяет, что индекс ссылок совпадает со ссылками комнат.
func checkLinks(t *testing.T, s *CallStore) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	links := 0
	for id, r := range s.rooms {
		if r.GuestLink == nil {
			continue
		}
		links++
		if s.byLink[r.GuestLink.Token] != id || r.GuestLink.CallID != id {
			t.Errorf("room %v: link %q not indexed", id, r.GuestLink.Token)
		}
	}
	if len(s.byLink) != links {
		t.Errorf("stale link index: %d entries, %d links", len(s.byLink), links)
	}
}

func TestGuestLinkCreateIdempotent(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "a")
	mustJoin(t, s, groupA, 2, "b")

	snap, created, err := s.CreateGuestLink(groupA, 1, testLink("link-token-aaaaaaaa"))
	if err != nil || !created {
		t.Fatalf("first create: created %v, err %v", created, err)
	}
	if snap.GuestLink == nil || snap.GuestLink.Token != "link-token-aaaaaaaa" || snap.GuestLink.CallID != snap.ID {
		t.Fatalf("snapshot link = %+v", snap.GuestLink)
	}
	// Другой участник, другой токен: возвращается та же ссылка.
	snap, created, err = s.CreateGuestLink(groupA, 2, testLink("link-token-bbbbbbbb"))
	if err != nil || created || snap.GuestLink.Token != "link-token-aaaaaaaa" {
		t.Fatalf("second create: created %v, link %+v, err %v", created, snap.GuestLink, err)
	}
	if _, ok := s.SnapshotByGuestLink("link-token-bbbbbbbb"); ok {
		t.Error("discarded token must not open the room")
	}
	got, ok := s.SnapshotByGuestLink("link-token-aaaaaaaa")
	if !ok || got.ID != snap.ID || got.GuestLink == nil {
		t.Fatalf("SnapshotByGuestLink = %+v, %v", got, ok)
	}
	// Снимок — копия: правка не попадает в хранилище.
	got.GuestLink.Token = "changed"
	if again, _ := s.SnapshotByChat(groupA); again.GuestLink.Token != "link-token-aaaaaaaa" {
		t.Error("snapshot shares the link with the store")
	}
	checkLinks(t, s)
}

func TestGuestLinkAccessErrors(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "a")
	seedDirect(s, callID(3), directC, directPeer(1, "d1"), directPeer(2, "d2"))

	// Нет звонка в чате, нет места в звонке.
	for _, tc := range []struct {
		chatID, userID int64
	}{{groupB, 1}, {groupA, 2}} {
		if _, _, err := s.CreateGuestLink(tc.chatID, tc.userID, testLink("link-token-aaaaaaaa")); !errors.Is(err, call.ErrNotInCall) {
			t.Errorf("create chat %d user %d: %v, want ErrNotInCall", tc.chatID, tc.userID, err)
		}
		if _, _, err := s.RevokeGuestLink(tc.chatID, tc.userID); !errors.Is(err, call.ErrNotInCall) {
			t.Errorf("revoke chat %d user %d: %v, want ErrNotInCall", tc.chatID, tc.userID, err)
		}
	}
	// Личный звонок — только группа; отзыв идемпотентен.
	if _, _, err := s.CreateGuestLink(directC, 1, testLink("link-token-aaaaaaaa")); !errors.Is(err, call.ErrGroupOnly) {
		t.Errorf("create in direct call: %v, want ErrGroupOnly", err)
	}
	if _, revoked, err := s.RevokeGuestLink(directC, 1); err != nil || revoked {
		t.Errorf("revoke in direct call: revoked %v, err %v", revoked, err)
	}
	// Неотвеченный вызов.
	s.mu.Lock()
	s.rooms[callID(1)].State = call.StateRinging
	s.mu.Unlock()
	if _, _, err := s.CreateGuestLink(groupA, 1, testLink("link-token-aaaaaaaa")); !errors.Is(err, call.ErrCallNotActive) {
		t.Errorf("create in ringing room: %v, want ErrCallNotActive", err)
	}
	s.mu.Lock()
	s.rooms[callID(1)].State = call.StateActive
	s.mu.Unlock()
	// Пустой токен и токен, занятый другой комнатой.
	if _, _, err := s.CreateGuestLink(groupA, 1, testLink("")); !errors.Is(err, call.ErrGuestTokenExists) {
		t.Errorf("empty token: %v", err)
	}
	mustJoin(t, s, groupB, 5, "e")
	if _, _, err := s.CreateGuestLink(groupB, 5, testLink("link-token-aaaaaaaa")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateGuestLink(groupA, 1, testLink("link-token-aaaaaaaa")); !errors.Is(err, call.ErrGuestTokenExists) {
		t.Errorf("token of another room: %v, want ErrGuestTokenExists", err)
	}
	if snap, _ := s.SnapshotByChat(groupA); snap.GuestLink != nil {
		t.Error("failed create changed the room")
	}
	checkLinks(t, s)
}

func TestGuestLinkHeldSeatCounts(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "a")
	mustJoin(t, s, groupA, 2, "b")
	s.ConnectionLost("a", t0)
	if _, created, err := s.CreateGuestLink(groupA, 1, testLink("link-token-aaaaaaaa")); err != nil || !created {
		t.Fatalf("user with held seat: created %v, err %v", created, err)
	}
}

func TestGuestLinkRevoke(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "a")
	mustJoin(t, s, groupA, 2, "b")
	if _, _, err := s.CreateGuestLink(groupA, 1, testLink("link-token-aaaaaaaa")); err != nil {
		t.Fatal(err)
	}
	room, _ := s.SnapshotByChat(groupA)
	if _, err := joinGuest(s, room.ID, "guest-peer-0000001", "g", t0); err != nil {
		t.Fatal(err)
	}

	snap, revoked, err := s.RevokeGuestLink(groupA, 2)
	if err != nil || !revoked || snap.GuestLink != nil {
		t.Fatalf("revoke: revoked %v, link %+v, err %v", revoked, snap.GuestLink, err)
	}
	if _, ok := s.SnapshotByGuestLink("link-token-aaaaaaaa"); ok {
		t.Error("revoked link still opens the room")
	}
	// Вошедший гость остаётся.
	if len(snap.Peers) != 3 || !snap.Peers[2].IsGuest {
		t.Errorf("peers after revoke = %+v", snap.Peers)
	}
	if _, revoked, err := s.RevokeGuestLink(groupA, 2); err != nil || revoked {
		t.Errorf("repeated revoke: revoked %v, err %v", revoked, err)
	}
	// После отзыва можно создать новую ссылку.
	snap, created, err := s.CreateGuestLink(groupA, 1, testLink("link-token-cccccccc"))
	if err != nil || !created || snap.GuestLink.Token != "link-token-cccccccc" {
		t.Fatalf("create after revoke: created %v, err %v", created, err)
	}
	checkLinks(t, s)
}

func TestGuestLinkDiesWithRoom(t *testing.T) {
	s := NewCallStore()
	mustJoin(t, s, groupA, 1, "a")
	if _, _, err := s.CreateGuestLink(groupA, 1, testLink("link-token-aaaaaaaa")); err != nil {
		t.Fatal(err)
	}
	room, _ := s.SnapshotByChat(groupA)
	if _, err := joinGuest(s, room.ID, "guest-peer-0000001", "g", t0); err != nil {
		t.Fatal(err)
	}
	// Последний пользователь ушёл: комната закрыта вместе со ссылкой, гость
	// её не удерживает.
	if _, err := s.Leave("a", room.ID, t0); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.SnapshotByGuestLink("link-token-aaaaaaaa"); ok {
		t.Error("link of a closed room still opens it")
	}
	checkLinks(t, s)

	// Новая комната того же чата ссылки не наследует.
	mustJoin(t, s, groupA, 1, "a2")
	if snap, _ := s.SnapshotByChat(groupA); snap.GuestLink != nil {
		t.Errorf("new room has link %+v", snap.GuestLink)
	}
	if _, _, err := s.CreateGuestLink(groupA, 1, testLink("link-token-aaaaaaaa")); err != nil {
		t.Errorf("token of a closed room must be free: %v", err)
	}

	// Закрытие по ExpireLost тоже чистит индекс.
	s.ConnectionLost("a2", t0)
	s.ExpireLost(t0.Add(call.ReconnectGrace))
	if _, ok := s.SnapshotByGuestLink("link-token-aaaaaaaa"); ok {
		t.Error("link survived ExpireLost")
	}
	checkLinks(t, s)
	checkIndexes(t, s)
}

// Одновременное создание ссылки всеми участниками: ровно одна ссылка.
func TestRaceGuestLinkCreate(t *testing.T) {
	s := NewCallStore()
	for i := range call.Capacity {
		mustJoin(t, s, groupA, int64(i+1), fmt.Sprintf("c%d", i))
	}
	var created atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	tokens := make([]string, call.Capacity)
	for i := range call.Capacity {
		wg.Go(func() {
			<-start
			snap, ok, err := s.CreateGuestLink(groupA, int64(i+1), testLink(fmt.Sprintf("link-token-%08d", i)))
			if err != nil {
				t.Errorf("create: %v", err)
				return
			}
			if ok {
				created.Add(1)
			}
			tokens[i] = snap.GuestLink.Token
			if i%2 == 0 {
				_, _ = s.SnapshotByGuestLink(snap.GuestLink.Token)
			}
		})
	}
	close(start)
	wg.Wait()
	if created.Load() != 1 {
		t.Errorf("created %d links, want 1", created.Load())
	}
	for _, tok := range tokens[1:] {
		if tok != tokens[0] {
			t.Errorf("participants got different links: %v", tokens)
			break
		}
	}
	checkLinks(t, s)
}
