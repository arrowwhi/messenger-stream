//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

func TestInviteRepo_LimitUnderConcurrentCreates(t *testing.T) {
	db := newAuthDB(t)
	ctx := context.Background()
	anna := authFixtureUser(t, db, "anna", "Анна")

	const attempts = 30
	var (
		wg              sync.WaitGroup
		mu              sync.Mutex
		created, denied int
		other           []error
	)
	for i := range attempts {
		wg.Go(func() {
			_, err := db.invites.Create(ctx, anna.ID, authFixtureCode(i))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				created++
			case errors.Is(err, user.ErrInviteLimit):
				denied++
			default:
				other = append(other, err)
			}
		})
	}
	wg.Wait()

	if len(other) > 0 || created != user.MaxActiveInvites || denied != attempts-user.MaxActiveInvites {
		t.Fatalf("created %d, denied %d, errors %v; want %d / %d", created, denied, other,
			user.MaxActiveInvites, attempts-user.MaxActiveInvites)
	}

	// Отзыв освобождает место, использованные в лимит не входят.
	list, err := db.invites.ListByCreator(ctx, anna.ID, 0, 100)
	if err != nil || len(list) != user.MaxActiveInvites {
		t.Fatalf("ListByCreator = %d, %v", len(list), err)
	}
	if err := db.invites.Revoke(ctx, list[0].Invite.ID, anna.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.invites.Create(ctx, anna.ID, authFixtureCode(100)); err != nil {
		t.Errorf("create after revoke: %v", err)
	}
	if _, err := db.invites.Create(ctx, anna.ID, authFixtureCode(101)); !errors.Is(err, user.ErrInviteLimit) {
		t.Errorf("create over limit: %v", err)
	}

	// Несуществующий автор.
	if _, err := db.invites.Create(ctx, 999, authFixtureCode(102)); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("create for missing user: %v", err)
	}
}

// redeem — погашение инвайта так же, как в регистрации: блокировка, новый
// пользователь, отметка об использовании — в одной транзакции.
func redeem(ctx context.Context, db *authDB, code, login string) error {
	return db.tx.WithinTx(ctx, func(ctx context.Context) error {
		inv, err := db.invites.LockActiveByCode(ctx, code)
		if err != nil {
			return err
		}
		u, err := db.users.Create(ctx, user.User{Login: login, Name: login, PasswordHash: "$h"})
		if err != nil {
			return err
		}
		return db.invites.MarkUsed(ctx, inv.ID, u.ID, time.Now())
	})
}

func TestInviteRepo_RedeemIsOneTimeUnderRace(t *testing.T) {
	db := newAuthDB(t)
	ctx := context.Background()
	anna := authFixtureUser(t, db, "anna", "Анна")
	inv := authFixtureInvite(t, db, anna.ID, 1)

	const racers = 8
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		ok   int
		errs []error
	)
	for i := range racers {
		wg.Go(func() {
			err := redeem(ctx, db, inv.Code, fmt.Sprintf("racer%d", i))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
				return
			}
			errs = append(errs, err)
		})
	}
	wg.Wait()

	if ok != 1 {
		t.Fatalf("successful redemptions = %d, want 1 (errors: %v)", ok, errs)
	}
	for _, err := range errs {
		if !errors.Is(err, user.ErrInviteInvalid) {
			t.Errorf("loser error = %v, want ErrInviteInvalid", err)
		}
	}
	// Проигравшие транзакции откатились: пользователь создан ровно один.
	var users int
	if err := db.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE login LIKE 'racer%'`).Scan(&users); err != nil || users != 1 {
		t.Errorf("racer users = %d, %v; want 1", users, err)
	}

	got, err := db.invites.ByCode(ctx, inv.Code)
	if err != nil || got.Status() != user.InviteUsed || got.UsedBy == 0 {
		t.Errorf("redeemed invite = %+v, %v", got, err)
	}
}

func TestInviteRepo_LoginTakenKeepsInviteActive(t *testing.T) {
	db := newAuthDB(t)
	ctx := context.Background()
	anna := authFixtureUser(t, db, "anna", "Анна")
	inv := authFixtureInvite(t, db, anna.ID, 1)

	if err := redeem(ctx, db, inv.Code, "anna"); !errors.Is(err, user.ErrLoginTaken) {
		t.Fatalf("redeem with taken login = %v", err)
	}
	got, _ := db.invites.ByCode(ctx, inv.Code)
	if got.Status() != user.InviteActive {
		t.Errorf("invite after failed registration = %q, want active", got.Status())
	}
	if err := redeem(ctx, db, inv.Code, "masha"); err != nil {
		t.Errorf("redeem after rollback = %v", err)
	}
}

func TestInviteRepo_RevokeAndLock(t *testing.T) {
	db := newAuthDB(t)
	ctx := context.Background()
	anna := authFixtureUser(t, db, "anna", "Анна")
	oleg := authFixtureUser(t, db, "oleg", "Олег")
	active := authFixtureInvite(t, db, anna.ID, 1)
	toUse := authFixtureInvite(t, db, anna.ID, 2)
	if err := redeem(ctx, db, toUse.Code, "masha"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()

	if err := db.invites.Revoke(ctx, active.ID, oleg.ID, now); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("revoke someone else's invite = %v, want ErrNotFound", err)
	}
	if err := db.invites.Revoke(ctx, 999, anna.ID, now); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("revoke missing invite = %v, want ErrNotFound", err)
	}
	if err := db.invites.Revoke(ctx, toUse.ID, anna.ID, now); !errors.Is(err, user.ErrInviteUsed) {
		t.Errorf("revoke used invite = %v, want ErrInviteUsed", err)
	}
	if err := db.invites.Revoke(ctx, active.ID, anna.ID, now); err != nil {
		t.Errorf("revoke active invite = %v", err)
	}
	if err := db.invites.Revoke(ctx, active.ID, anna.ID, now); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("revoke twice = %v, want ErrNotFound", err)
	}

	// Отозванный и использованный не блокируются; несуществующий — тоже invalid.
	for _, code := range []string{active.Code, toUse.Code, authFixtureCode(999)} {
		err := db.tx.WithinTx(ctx, func(ctx context.Context) error {
			_, err := db.invites.LockActiveByCode(ctx, code)
			return err
		})
		if !errors.Is(err, user.ErrInviteInvalid) {
			t.Errorf("LockActiveByCode(%s) = %v, want ErrInviteInvalid", code, err)
		}
	}
	if err := db.invites.MarkUsed(ctx, active.ID, oleg.ID, now); !errors.Is(err, user.ErrInviteInvalid) {
		t.Errorf("MarkUsed(revoked) = %v, want ErrInviteInvalid", err)
	}
	if _, err := db.invites.ByCode(ctx, authFixtureCode(999)); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("ByCode(missing) = %v", err)
	}
}

func TestInviteRepo_ListByCreatorPages(t *testing.T) {
	db := newAuthDB(t)
	ctx := context.Background()
	anna := authFixtureUser(t, db, "anna", "Анна")
	oleg := authFixtureUser(t, db, "oleg", "Олег")

	ids := make([]int64, 0, 5)
	for i := range 5 {
		ids = append(ids, authFixtureInvite(t, db, anna.ID, i).ID)
	}
	authFixtureInvite(t, db, oleg.ID, 50) // чужой
	if err := db.invites.Revoke(ctx, ids[1], anna.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := redeem(ctx, db, authFixtureCode(3), "masha"); err != nil {
		t.Fatal(err)
	}

	// Новые первыми, без отозванного ids[1]: 4, 3 (used), 2, 0.
	var got []int64
	var before int64
	for {
		page, err := db.invites.ListByCreator(ctx, anna.ID, before, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range page {
			got = append(got, it.Invite.ID)
			if it.Invite.ID == ids[3] {
				if it.UsedBy == nil || it.UsedBy.Login != "masha" || it.UsedBy.PasswordHash != "" {
					t.Errorf("used invite profile = %+v", it.UsedBy)
				}
			} else if it.UsedBy != nil {
				t.Errorf("active invite %d has used_by %+v", it.Invite.ID, it.UsedBy)
			}
		}
		if len(page) < 2 {
			break
		}
		before = page[len(page)-1].Invite.ID
	}
	want := []int64{ids[4], ids[3], ids[2], ids[0]}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("listed %v, want %v", got, want)
	}
}
