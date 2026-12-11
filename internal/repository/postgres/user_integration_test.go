//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

func TestUserRepo(t *testing.T) {
	db := newAuthDB(t)
	ctx := context.Background()

	anna, err := db.users.Create(ctx, user.User{Login: "anna", Name: "Анна", Email: "anna@example.org", PasswordHash: "$h1"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if anna.ID == 0 || anna.CreatedAt.IsZero() || anna.Email != "anna@example.org" {
		t.Errorf("created = %+v", anna)
	}

	t.Run("login is unique", func(t *testing.T) {
		_, err := db.users.Create(ctx, user.User{Login: "anna", Name: "Другая", PasswordHash: "$h"})
		if !errors.Is(err, user.ErrLoginTaken) {
			t.Errorf("duplicate login: %v, want ErrLoginTaken", err)
		}
	})

	t.Run("lookups", func(t *testing.T) {
		if u, err := db.users.ByID(ctx, anna.ID); err != nil || u.Login != "anna" || u.PasswordHash != "$h1" {
			t.Errorf("ByID = %+v, %v", u, err)
		}
		if u, err := db.users.ByLogin(ctx, "anna"); err != nil || u.ID != anna.ID {
			t.Errorf("ByLogin = %+v, %v", u, err)
		}
		if _, err := db.users.ByID(ctx, 999); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("ByID(missing) = %v", err)
		}
		if _, err := db.users.ByLogin(ctx, "ghost"); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("ByLogin(missing) = %v", err)
		}
	})

	t.Run("update profile", func(t *testing.T) {
		name := "Аня"
		u, err := db.users.UpdateProfile(ctx, anna.ID, user.ProfileUpdate{Name: &name})
		if err != nil || u.Name != "Аня" || u.Email != "anna@example.org" {
			t.Errorf("update name only = %+v, %v", u, err)
		}
		empty := ""
		u, err = db.users.UpdateProfile(ctx, anna.ID, user.ProfileUpdate{Email: &empty})
		if err != nil || u.Name != "Аня" || u.Email != "" {
			t.Errorf("clear email = %+v, %v", u, err)
		}
		var isNull bool
		if err := db.pool.QueryRow(ctx, `SELECT email IS NULL FROM users WHERE id = $1`, anna.ID).Scan(&isNull); err != nil || !isNull {
			t.Errorf("empty email must be stored as NULL: %v, %v", isNull, err)
		}
		if _, err := db.users.UpdateProfile(ctx, 999, user.ProfileUpdate{Name: &name}); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("update missing = %v", err)
		}
	})

	t.Run("set password hash", func(t *testing.T) {
		if err := db.users.SetPasswordHash(ctx, anna.ID, "$h2"); err != nil {
			t.Fatal(err)
		}
		if u, _ := db.users.ByID(ctx, anna.ID); u.PasswordHash != "$h2" {
			t.Errorf("hash = %q", u.PasswordHash)
		}
		if err := db.users.SetPasswordHash(ctx, 999, "$h"); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("SetPasswordHash(missing) = %v", err)
		}
	})
}

func TestUserRepo_ByIDsKeepsOrder(t *testing.T) {
	db := newAuthDB(t)
	ctx := context.Background()
	a := authFixtureUser(t, db, "aaa", "A")
	b := authFixtureUser(t, db, "bbb", "B")
	c := authFixtureUser(t, db, "ccc", "C")

	got, err := db.users.ByIDs(ctx, []int64{c.ID, 999, a.ID, b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ID != c.ID || got[1].ID != a.ID || got[2].ID != b.ID {
		t.Errorf("ByIDs order = %v", got)
	}
	if got, err := db.users.ByIDs(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Errorf("ByIDs(nil) = %#v, %v", got, err)
	}
}

func TestUserRepo_SearchAndCursor(t *testing.T) {
	db := newAuthDB(t)
	ctx := context.Background()
	me := authFixtureUser(t, db, "me_user", "Я")
	// Имена в разном регистре: сортировка без учёта регистра, равные имена — по id.
	authFixtureUser(t, db, "boris", "boris")
	authFixtureUser(t, db, "anna", "Anna")
	authFixtureUser(t, db, "anna2", "anna")
	authFixtureUser(t, db, "carl", "Carl")
	authFixtureUser(t, db, "masha_b", "Маша")

	var names []string
	var after *user.UserKey
	for range 10 {
		page, err := db.users.Search(ctx, user.UserSearch{ExcludeID: me.ID, After: after, Limit: 2})
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range page {
			if u.ID == me.ID {
				t.Error("search must not return the current user")
			}
			names = append(names, u.Name)
		}
		if len(page) < 2 {
			break
		}
		last := page[len(page)-1]
		after = &user.UserKey{Name: last.Name, ID: last.ID}
	}
	want := []string{"Anna", "anna", "boris", "Carl", "Маша"}
	if len(names) != len(want) {
		t.Fatalf("paged names = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("paged names = %v, want %v", names, want)
		}
	}

	// q — подстрока имени или логина без учёта регистра; % и _ — обычные символы.
	for q, wantN := range map[string]int{"ANN": 2, "masha_": 1, "%": 0, "_b": 1, "ар": 0, "ша": 1} {
		got, err := db.users.Search(ctx, user.UserSearch{ExcludeID: me.ID, Query: q, Limit: 50})
		if err != nil || len(got) != wantN {
			t.Errorf("Search(q=%q) = %d users, %v; want %d", q, len(got), err, wantN)
		}
	}
}
