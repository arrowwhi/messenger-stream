//go:build integration

package postgres_test

import (
	"reflect"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

func TestChatMemberRepo(t *testing.T) {
	db := newChatDB(t)

	t.Run("ListAndIDs", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureUsers(t, db, "Яна", "Борис", "Анна", "Борис")
		g := chatFixtureGroup(t, db, u[0], u[3], u[2], u[1])

		list, err := db.members.List(ctx, g.ID)
		chatMust(t, "List", err)
		got := make([]int64, 0, len(list))
		for _, m := range list {
			got = append(got, m.User.ID)
			if m.IsOwner != (m.User.ID == u[0]) || m.JoinedAt.IsZero() || m.User.PasswordHash != "" || m.User.Login == "" {
				t.Errorf("member %+v", m)
			}
		}
		// Владелец первым, затем по имени, тёзки — по id.
		if want := []int64{u[0], u[2], u[1], u[3]}; !reflect.DeepEqual(got, want) {
			t.Errorf("List order = %v, want %v", got, want)
		}

		ids, err := db.members.IDs(ctx, g.ID)
		chatMust(t, "IDs", err)
		if !reflect.DeepEqual(ids, u) {
			t.Errorf("IDs = %v, want %v", ids, u)
		}

		d := chatFixtureDirect(t, db, u[1], u[2])
		list, err = db.members.List(ctx, d.ID)
		chatMust(t, "List direct", err)
		if len(list) != 2 || list[0].IsOwner || list[1].IsOwner {
			t.Errorf("direct members = %+v, want two without owner", list)
		}

		chats, err := db.members.ChatIDs(ctx, u[1])
		chatMust(t, "ChatIDs", err)
		if want := []int64{g.ID, d.ID}; !reflect.DeepEqual(chats, want) {
			t.Errorf("ChatIDs = %v, want %v", chats, want)
		}
		chats, err = db.members.ChatIDs(ctx, 9999)
		chatMust(t, "ChatIDs of nobody", err)
		if len(chats) != 0 {
			t.Errorf("ChatIDs of nobody = %v", chats)
		}

		_, err = db.members.List(ctx, 9999)
		chatWantErr(t, "List missing", err, chat.ErrChatNotFound)
		_, err = db.members.IDs(ctx, 9999)
		chatWantErr(t, "IDs missing", err, chat.ErrChatNotFound)
	})

	t.Run("Get", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 3)
		g := chatFixtureGroup(t, db, u[0], u[1])

		m, err := db.members.Get(ctx, g.ID, u[1])
		chatMust(t, "Get", err)
		if m.ChatID != g.ID || m.UserID != u[1] || m.LastReadMessageID != 0 || m.JoinedAt.IsZero() {
			t.Errorf("member = %+v", m)
		}
		_, err = db.members.Get(ctx, g.ID, u[2])
		chatWantErr(t, "Get non-member", err, chat.ErrNotMember)
	})

	t.Run("AddAndCatchUp", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 5)
		g := chatFixtureGroup(t, db, u[0], u[1])
		last := chatFixtureText(t, db, g.ID, u[1])

		added, err := db.members.Add(ctx, g.ID, []int64{u[3], u[1], u[2], u[3], u[0]})
		chatMust(t, "Add", err)
		if want := []int64{u[3], u[2]}; !reflect.DeepEqual(added, want) {
			t.Errorf("added = %v, want %v", added, want)
		}
		for _, id := range added {
			m, err := db.members.Get(ctx, g.ID, id)
			chatMust(t, "Get added", err)
			if m.LastReadMessageID != last.ID {
				t.Errorf("new member %d pointer = %d, want %d", id, m.LastReadMessageID, last.ID)
			}
		}
		old, err := db.members.Get(ctx, g.ID, u[1])
		chatMust(t, "Get old", err)
		if old.LastReadMessageID != 0 {
			t.Errorf("existing member pointer changed to %d", old.LastReadMessageID)
		}

		added, err = db.members.Add(ctx, g.ID, []int64{u[1]})
		chatMust(t, "Add existing", err)
		if len(added) != 0 || added == nil {
			t.Errorf("Add existing = %#v, want empty", added)
		}
		_, err = db.members.Add(ctx, g.ID, []int64{u[4], 9999})
		chatWantErr(t, "Add missing user", err, chat.ErrUserNotFound)
		_, err = db.members.Get(ctx, g.ID, u[4])
		chatWantErr(t, "Add is atomic", err, chat.ErrNotMember)

		d := chatFixtureDirect(t, db, u[0], u[1])
		_, err = db.members.Add(ctx, d.ID, []int64{u[2]})
		chatWantErr(t, "Add direct", err, chat.ErrGroupOnly)
		_, err = db.members.Add(ctx, 9999, []int64{u[2]})
		chatWantErr(t, "Add missing chat", err, chat.ErrChatNotFound)

		// Новичок в пустой группе — указатель 0.
		empty := chatFixtureGroup(t, db, u[0])
		_, err = db.members.Add(ctx, empty.ID, []int64{u[1]})
		chatMust(t, "Add to empty", err)
		if m, _ := db.members.Get(ctx, empty.ID, u[1]); m.LastReadMessageID != 0 {
			t.Errorf("pointer in empty group = %d", m.LastReadMessageID)
		}

		// CatchUp после системного сообщения: новички не видят его непрочитанным.
		sys, err := db.messages.InsertSystem(ctx, g.ID, u[0], chat.SystemEvent{Type: chat.EventMembersAdded, UserIDs: []int64{u[3], u[2]}})
		chatMust(t, "InsertSystem", err)
		chatMust(t, "CatchUp", db.members.CatchUp(ctx, g.ID, []int64{u[3], u[2], u[4]}))
		for _, id := range []int64{u[3], u[2]} {
			v, err := db.chats.GetView(ctx, g.ID, id)
			chatMust(t, "GetView", err)
			if v.MyLastReadMessageID != sys.ID || v.UnreadCount != 0 {
				t.Errorf("after CatchUp member %d: pointer %d unread %d", id, v.MyLastReadMessageID, v.UnreadCount)
			}
		}
		// Остальных CatchUp не трогает.
		if m, _ := db.members.Get(ctx, g.ID, u[1]); m.LastReadMessageID != 0 {
			t.Errorf("CatchUp moved a member not listed: %d", m.LastReadMessageID)
		}
		chatMust(t, "CatchUp empty", db.members.CatchUp(ctx, g.ID, nil))
	})

	t.Run("Remove", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 3)
		g := chatFixtureGroup(t, db, u[0], u[1])

		remove := func(chatID, userID int64) error {
			deleted, err := db.members.Remove(ctx, chatID, userID)
			if deleted {
				t.Fatalf("Remove(%d, %d) deleted the group", chatID, userID)
			}
			return err
		}
		chatMust(t, "Remove", remove(g.ID, u[1]))
		_, err := db.members.Get(ctx, g.ID, u[1])
		chatWantErr(t, "removed", err, chat.ErrNotMember)
		chatWantErr(t, "Remove again", remove(g.ID, u[1]), chat.ErrNotMember)
		chatWantErr(t, "Remove stranger", remove(g.ID, u[2]), chat.ErrNotMember)

		// Владелец при других участниках не выходит.
		g2 := chatFixtureGroup(t, db, u[0], u[1])
		chatWantErr(t, "Remove owner", remove(g2.ID, u[0]), chat.ErrOwnerMustTransfer)

		d := chatFixtureDirect(t, db, u[0], u[1])
		chatWantErr(t, "Remove direct", remove(d.ID, u[1]), chat.ErrGroupOnly)
		chatWantErr(t, "Remove missing chat", remove(9999, u[1]), chat.ErrChatNotFound)
	})

	t.Run("RemoveSoleOwnerDeletesGroup", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])
		other := chatFixtureGroup(t, db, u[0], u[1])

		m1 := chatFixtureText(t, db, g.ID, u[0])
		m2 := chatFixtureText(t, db, g.ID, u[1])
		if _, _, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "ответ", ReplyToID: m1.ID}); err != nil {
			t.Fatalf("reply: %v", err)
		}
		for _, id := range []int64{m1.ID, m2.ID} {
			_, err := db.reactions.Set(ctx, id, u[0], chat.EmojiFire)
			chatMust(t, "Set reaction", err)
		}
		keep := chatFixtureText(t, db, other.ID, u[0])
		_, err := db.reactions.Set(ctx, keep.ID, u[1], chat.EmojiFire)
		chatMust(t, "Set reaction other", err)

		// Участник выходит — владелец остаётся один.
		deleted, err := db.members.Remove(ctx, g.ID, u[1])
		chatMust(t, "member leaves", err)
		if deleted {
			t.Fatal("member leaving must not delete the group")
		}
		deleted, err = db.members.Remove(ctx, g.ID, u[0])
		chatMust(t, "sole owner leaves", err)
		if !deleted {
			t.Fatal("sole owner leaving must delete the group")
		}

		_, err = db.chats.Get(ctx, g.ID)
		chatWantErr(t, "Get deleted", err, chat.ErrChatNotFound)
		for _, q := range []struct{ what, sql string }{
			{"members", `SELECT count(*) FROM chat_members WHERE chat_id = $1`},
			{"messages", `SELECT count(*) FROM messages WHERE chat_id = $1`},
			{"reactions", `SELECT count(*) FROM reactions r JOIN messages m ON m.id = r.message_id WHERE m.chat_id = $1`},
		} {
			if n := chatCount(t, db, q.sql, g.ID); n != 0 {
				t.Errorf("%s of deleted group = %d, want 0", q.what, n)
			}
		}
		if n := chatCount(t, db, `SELECT count(*) FROM reactions WHERE message_id = ANY($1)`, []int64{m1.ID, m2.ID}); n != 0 {
			t.Errorf("reactions on deleted messages = %d, want 0", n)
		}
		// Другая группа не задета.
		if n := chatCount(t, db, `SELECT count(*) FROM messages WHERE chat_id = $1`, other.ID); n != 1 {
			t.Errorf("messages of other group = %d, want 1", n)
		}
		if n := chatCount(t, db, `SELECT count(*) FROM reactions`); n != 1 {
			t.Errorf("reactions left = %d, want 1", n)
		}
		_, err = db.members.Remove(ctx, g.ID, u[0])
		chatWantErr(t, "Remove from deleted", err, chat.ErrChatNotFound)
	})

	t.Run("TransferOwnership", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 3)
		g := chatFixtureGroup(t, db, u[0], u[1])

		chatMust(t, "Transfer", db.members.TransferOwnership(ctx, g.ID, u[1]))
		got, err := db.chats.Get(ctx, g.ID)
		chatMust(t, "Get", err)
		if got.OwnerID != u[1] {
			t.Errorf("owner = %d, want %d", got.OwnerID, u[1])
		}
		if _, err := db.members.Get(ctx, g.ID, u[0]); err != nil {
			t.Errorf("previous owner must stay a member: %v", err)
		}
		_, err = db.members.Remove(ctx, g.ID, u[0])
		chatMust(t, "previous owner leaves", err)
		chatMust(t, "Add back", func() error { _, err := db.members.Add(ctx, g.ID, []int64{u[0]}); return err }())
		_, err = db.members.Remove(ctx, g.ID, u[1])
		chatWantErr(t, "new owner leaves", err, chat.ErrOwnerMustTransfer)

		chatWantErr(t, "Transfer to stranger", db.members.TransferOwnership(ctx, g.ID, u[2]), chat.ErrNotMember)
		d := chatFixtureDirect(t, db, u[0], u[1])
		chatWantErr(t, "Transfer direct", db.members.TransferOwnership(ctx, d.ID, u[1]), chat.ErrGroupOnly)
		chatWantErr(t, "Transfer missing chat", db.members.TransferOwnership(ctx, 9999, u[1]), chat.ErrChatNotFound)
	})

	t.Run("AdvanceReadAndReadState", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 3)
		g := chatFixtureGroup(t, db, u[0], u[1])
		other := chatFixtureGroup(t, db, u[0], u[1])
		m1 := chatFixtureText(t, db, g.ID, u[0])
		foreign := chatFixtureText(t, db, other.ID, u[0])
		m2 := chatFixtureText(t, db, g.ID, u[0])

		mine, others, err := db.members.ReadState(ctx, g.ID, u[0])
		chatMust(t, "ReadState", err)
		if mine != 0 || others != 0 {
			t.Errorf("initial read state = %d, %d", mine, others)
		}

		changed, err := db.members.AdvanceRead(ctx, g.ID, u[1], m2.ID)
		chatMust(t, "AdvanceRead forward", err)
		if !changed {
			t.Error("forward move must report changed")
		}
		changed, err = db.members.AdvanceRead(ctx, g.ID, u[1], m1.ID)
		chatMust(t, "AdvanceRead back", err)
		if changed {
			t.Error("backward move must not change the pointer")
		}
		changed, err = db.members.AdvanceRead(ctx, g.ID, u[1], m2.ID)
		chatMust(t, "AdvanceRead same", err)
		if changed {
			t.Error("same value must not report changed")
		}
		if m, _ := db.members.Get(ctx, g.ID, u[1]); m.LastReadMessageID != m2.ID {
			t.Errorf("pointer = %d, want %d", m.LastReadMessageID, m2.ID)
		}

		_, err = db.members.AdvanceRead(ctx, g.ID, u[0], foreign.ID)
		chatWantErr(t, "message of another chat", err, chat.ErrMessageNotFound)
		_, err = db.members.AdvanceRead(ctx, g.ID, u[0], 9999)
		chatWantErr(t, "missing message", err, chat.ErrMessageNotFound)
		_, err = db.members.AdvanceRead(ctx, g.ID, u[2], m1.ID)
		chatWantErr(t, "non-member", err, chat.ErrNotMember)

		mine, others, err = db.members.ReadState(ctx, g.ID, u[0])
		chatMust(t, "ReadState", err)
		if mine != 0 || others != m2.ID {
			t.Errorf("read state = %d, %d; want 0, %d", mine, others, m2.ID)
		}
		alone := chatFixtureGroup(t, db, u[2])
		mine, others, err = db.members.ReadState(ctx, alone.ID, u[2])
		chatMust(t, "ReadState alone", err)
		if mine != 0 || others != 0 {
			t.Errorf("alone read state = %d, %d", mine, others)
		}
		_, _, err = db.members.ReadState(ctx, g.ID, u[2])
		chatWantErr(t, "ReadState non-member", err, chat.ErrNotMember)
	})
}
