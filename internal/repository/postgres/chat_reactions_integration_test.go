//go:build integration

package postgres_test

import (
	"reflect"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

func TestChatReactionRepo(t *testing.T) {
	db := newChatDB(t)

	t.Run("SetReplaceRemove", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 3)
		g := chatFixtureGroup(t, db, u[0], u[1], u[2])
		m := chatFixtureText(t, db, g.ID, u[0])
		other := chatFixtureText(t, db, g.ID, u[0])

		list := func() []chat.ReactionGroup {
			t.Helper()
			groups, err := db.reactions.ListByMessage(ctx, m.ID)
			chatMust(t, "ListByMessage", err)
			return groups
		}
		set := func(user int64, e chat.Emoji, wantChanged bool) {
			t.Helper()
			changed, err := db.reactions.Set(ctx, m.ID, user, e)
			chatMust(t, "Set", err)
			if changed != wantChanged {
				t.Errorf("Set(%d, %s) changed = %v, want %v", user, e, changed, wantChanged)
			}
		}

		if got := list(); got == nil || len(got) != 0 {
			t.Errorf("no reactions = %#v, want empty", got)
		}
		set(u[0], chat.EmojiThumbsUp, true)
		set(u[1], chat.EmojiFire, true)
		set(u[2], chat.EmojiThumbsUp, true)
		set(u[2], chat.EmojiThumbsUp, false) // та же реакция повторно
		want := []chat.ReactionGroup{
			{Emoji: chat.EmojiThumbsUp, UserIDs: []int64{u[0], u[2]}},
			{Emoji: chat.EmojiFire, UserIDs: []int64{u[1]}},
		}
		if got := list(); !reflect.DeepEqual(got, want) {
			t.Errorf("groups = %+v, want %+v", got, want)
		}

		// Замена: реакция u[0] уходит из 👍 и встаёт в конец 🔥.
		set(u[0], chat.EmojiFire, true)
		want = []chat.ReactionGroup{
			{Emoji: chat.EmojiFire, UserIDs: []int64{u[1], u[0]}},
			{Emoji: chat.EmojiThumbsUp, UserIDs: []int64{u[2]}},
		}
		if got := list(); !reflect.DeepEqual(got, want) {
			t.Errorf("after replace = %+v, want %+v", got, want)
		}
		if n := chatCount(t, db, `SELECT count(*) FROM reactions WHERE message_id = $1`, m.ID); n != 3 {
			t.Errorf("reactions rows = %d, want 3 (one per user)", n)
		}

		changed, err := db.reactions.Remove(ctx, m.ID, u[1])
		chatMust(t, "Remove", err)
		if !changed {
			t.Error("Remove must report changed")
		}
		changed, err = db.reactions.Remove(ctx, m.ID, u[1])
		chatMust(t, "Remove again", err)
		if changed {
			t.Error("second Remove must be a no-op")
		}
		changed, err = db.reactions.Remove(ctx, 9999, u[1])
		chatMust(t, "Remove on missing message", err)
		if changed {
			t.Error("Remove on missing message must be a no-op")
		}
		// Порядок групп — по первой из оставшихся постановок: 👍 u[2] раньше 🔥 u[0].
		want = []chat.ReactionGroup{
			{Emoji: chat.EmojiThumbsUp, UserIDs: []int64{u[2]}},
			{Emoji: chat.EmojiFire, UserIDs: []int64{u[0]}},
		}
		if got := list(); !reflect.DeepEqual(got, want) {
			t.Errorf("after remove = %+v, want %+v", got, want)
		}

		// Реакции другого сообщения не смешиваются.
		_, err = db.reactions.Set(ctx, other.ID, u[1], chat.EmojiCry)
		chatMust(t, "Set other", err)
		got, err := db.messages.Get(ctx, other.ID)
		chatMust(t, "Get other", err)
		if !reflect.DeepEqual(got.Reactions, []chat.ReactionGroup{{Emoji: chat.EmojiCry, UserIDs: []int64{u[1]}}}) {
			t.Errorf("other message reactions = %+v", got.Reactions)
		}

		_, err = db.reactions.Set(ctx, 9999, u[0], chat.EmojiFire)
		chatWantErr(t, "Set on missing message", err, chat.ErrMessageNotFound)
		_, err = db.reactions.Set(ctx, m.ID, 9999, chat.EmojiFire)
		chatWantErr(t, "Set by missing user", err, chat.ErrUserNotFound)
	})
}
