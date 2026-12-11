//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

func TestSessionRepo(t *testing.T) {
	db := newAuthDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	anna := authFixtureUser(t, db, "anna", "Анна")
	oleg := authFixtureUser(t, db, "oleg", "Олег")

	s1 := authFixtureSession(t, db, anna.ID, 1, now, now.Add(user.SessionTTL))
	s2 := authFixtureSession(t, db, anna.ID, 2, now, now.Add(user.SessionTTL))
	expired := authFixtureSession(t, db, oleg.ID, 3, now.Add(-time.Hour), now.Add(-time.Minute))
	olegLive := authFixtureSession(t, db, oleg.ID, 4, now, now.Add(time.Hour))

	t.Run("by token hash", func(t *testing.T) {
		got, err := db.sessions.ByTokenHash(ctx, s1.TokenHash)
		if err != nil || got.ID != s1.ID || got.UserID != anna.ID || !got.ExpiresAt.Equal(s1.ExpiresAt) {
			t.Errorf("ByTokenHash = %+v, %v", got, err)
		}
		if _, err := db.sessions.ByTokenHash(ctx, make([]byte, 32)); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("ByTokenHash(missing) = %v", err)
		}
	})

	t.Run("touch", func(t *testing.T) {
		later := now.Add(48 * time.Hour)
		if err := db.sessions.Touch(ctx, s1.ID, later, later.Add(user.SessionTTL)); err != nil {
			t.Fatal(err)
		}
		got, _ := db.sessions.ByTokenHash(ctx, s1.TokenHash)
		if !got.LastSeenAt.Equal(later) || !got.ExpiresAt.Equal(later.Add(user.SessionTTL)) {
			t.Errorf("after Touch = %+v", got)
		}
	})

	t.Run("active ids", func(t *testing.T) {
		const missing = int64(1 << 40)
		got, err := db.sessions.ActiveIDs(ctx, []int64{s1.ID, s2.ID, expired.ID, olegLive.ID, missing}, now)
		slices.Sort(got)
		want := []int64{s1.ID, s2.ID, olegLive.ID}
		slices.Sort(want)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ActiveIDs = %v, %v; want %v (no expired, no missing)", got, err, want)
		}
		// Граница: expires_at == now — уже истекла (как у DeleteExpired).
		if got, err := db.sessions.ActiveIDs(ctx, []int64{olegLive.ID}, olegLive.ExpiresAt); err != nil || len(got) != 0 {
			t.Errorf("ActiveIDs at expires_at = %v, %v; want none", got, err)
		}
		if got, err := db.sessions.ActiveIDs(ctx, nil, now); err != nil || len(got) != 0 {
			t.Errorf("ActiveIDs(nil) = %v, %v", got, err)
		}
	})

	t.Run("delete expired", func(t *testing.T) {
		n, err := db.sessions.DeleteExpired(ctx, now)
		if err != nil || n != 1 {
			t.Fatalf("DeleteExpired = %d, %v; want 1", n, err)
		}
		if _, err := db.sessions.ByTokenHash(ctx, expired.TokenHash); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("expired session still there: %v", err)
		}
		if _, err := db.sessions.ByTokenHash(ctx, olegLive.TokenHash); err != nil {
			t.Errorf("live session deleted: %v", err)
		}
	})

	t.Run("delete one and by user", func(t *testing.T) {
		if err := db.sessions.Delete(ctx, s2.ID); err != nil {
			t.Fatal(err)
		}
		if err := db.sessions.Delete(ctx, s2.ID); err != nil {
			t.Errorf("deleting a missing session must not fail: %v", err)
		}
		if _, err := db.sessions.ByTokenHash(ctx, s1.TokenHash); err != nil {
			t.Errorf("other session of the user deleted: %v", err)
		}

		if err := db.sessions.DeleteByUser(ctx, anna.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.sessions.ByTokenHash(ctx, s1.TokenHash); !errors.Is(err, user.ErrNotFound) {
			t.Errorf("DeleteByUser left a session: %v", err)
		}
		if _, err := db.sessions.ByTokenHash(ctx, olegLive.TokenHash); err != nil {
			t.Errorf("DeleteByUser touched another user: %v", err)
		}
	})
}
