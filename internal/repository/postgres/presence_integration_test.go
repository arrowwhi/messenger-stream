//go:build integration

package postgres_test

import (
	"slices"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/presence"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
)

// contactIDs — id соседей по возрастанию.
func contactIDs(cs []presence.Contact) []int64 {
	out := make([]int64, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.UserID)
	}
	slices.Sort(out)
	return out
}

// Круг видимости: группа и личный чат с сообщениями — да, пустой личный чат —
// нет; без себя и без повторов; удаление из группы убирает соседа.
func TestPresenceRepo_Contacts(t *testing.T) {
	db := newChatDB(t)
	repo := postgres.NewPresenceRepo(db.pool)
	ctx := chatCtx(t)
	u := chatFixtureNUsers(t, db, 5) // 0 и 1 — личный с сообщением и группа; 2 — группа; 3 — пустой личный; 4 — никто

	group := chatFixtureGroup(t, db, u[0], u[1], u[2])
	direct := chatFixtureDirect(t, db, u[0], u[1])
	chatFixtureText(t, db, direct.ID, u[0])
	chatFixtureDirect(t, db, u[0], u[3])

	got, err := repo.Contacts(ctx, u[0])
	chatMust(t, "Contacts", err)
	if ids := contactIDs(got); !slices.Equal(ids, []int64{u[1], u[2]}) {
		t.Fatalf("contacts of u0 = %v, want %v", ids, []int64{u[1], u[2]})
	}
	for _, who := range []int64{u[3], u[4]} {
		got, err := repo.Contacts(ctx, who)
		chatMust(t, "Contacts", err)
		if len(got) != 0 {
			t.Fatalf("contacts of %d = %+v, want none", who, got)
		}
	}

	_, err = db.members.Remove(ctx, group.ID, u[2])
	chatMust(t, "Remove", err)
	got, err = repo.Contacts(ctx, u[2])
	chatMust(t, "Contacts", err)
	if len(got) != 0 {
		t.Fatalf("contacts of removed member = %+v", got)
	}
	got, err = repo.Contacts(ctx, u[1])
	chatMust(t, "Contacts", err)
	if ids := contactIDs(got); !slices.Equal(ids, []int64{u[0]}) {
		t.Fatalf("contacts of u1 = %v", ids)
	}
	if !got[0].LastSeenAt.IsZero() {
		t.Fatalf("never seen user has last_seen_at %v", got[0].LastSeenAt)
	}
}

// SetLastSeen пишет одним запросом и не затирает более позднее значение.
func TestPresenceRepo_SetLastSeen(t *testing.T) {
	db := newChatDB(t)
	repo := postgres.NewPresenceRepo(db.pool)
	ctx := chatCtx(t)
	u := chatFixtureNUsers(t, db, 2)
	chatFixtureGroup(t, db, u[0], u[1])

	t1 := time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	chatMust(t, "SetLastSeen", repo.SetLastSeen(ctx, u, t1))
	chatMust(t, "SetLastSeen older", repo.SetLastSeen(ctx, u[:1], t1.Add(-time.Hour)))
	chatMust(t, "SetLastSeen newer", repo.SetLastSeen(ctx, u[1:], t1.Add(time.Hour)))
	chatMust(t, "SetLastSeen empty", repo.SetLastSeen(ctx, nil, t1))

	got, err := repo.Contacts(ctx, u[1])
	chatMust(t, "Contacts", err)
	if len(got) != 1 || !got[0].LastSeenAt.Equal(t1) {
		t.Fatalf("u0 seen = %+v, want %v", got, t1)
	}
	got, err = repo.Contacts(ctx, u[0])
	chatMust(t, "Contacts", err)
	if len(got) != 1 || !got[0].LastSeenAt.Equal(t1.Add(time.Hour)) {
		t.Fatalf("u1 seen = %+v, want %v", got, t1.Add(time.Hour))
	}
}
