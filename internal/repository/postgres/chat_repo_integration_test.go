//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

func TestChatRepo(t *testing.T) {
	db := newChatDB(t)

	t.Run("OpenDirect", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)

		c, created, err := db.chats.OpenDirect(ctx, u[1], u[0])
		chatMust(t, "OpenDirect", err)
		if !created || c.Type != chat.TypeDirect || c.OwnerID != u[1] ||
			c.DirectUserLo != u[0] || c.DirectUserHi != u[1] || c.Title != "" || c.LastMessageID != 0 {
			t.Errorf("created chat = %+v, created=%v", c, created)
		}
		ids, err := db.members.IDs(ctx, c.ID)
		chatMust(t, "IDs", err)
		if !reflect.DeepEqual(ids, []int64{u[0], u[1]}) {
			t.Errorf("members = %v, want both", ids)
		}

		again, created, err := db.chats.OpenDirect(ctx, u[1], u[0])
		chatMust(t, "OpenDirect again", err)
		if created || again.ID != c.ID {
			t.Errorf("repeat: id %d created=%v, want %d false", again.ID, created, c.ID)
		}
		other, created, err := db.chats.OpenDirect(ctx, u[0], u[1])
		chatMust(t, "OpenDirect from peer", err)
		if created || other.ID != c.ID || other.OwnerID != u[1] {
			t.Errorf("from peer: %+v created=%v", other, created)
		}

		_, _, err = db.chats.OpenDirect(ctx, u[0], u[0])
		chatWantErr(t, "self", err, chat.ErrSelfChat)
		_, _, err = db.chats.OpenDirect(ctx, u[0], 9999)
		chatWantErr(t, "missing peer", err, chat.ErrUserNotFound)
		if n := chatCount(t, db, `SELECT count(*) FROM chats`); n != 1 {
			t.Errorf("chats = %d, want 1", n)
		}
	})

	t.Run("CreateGroup", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 3)

		c, err := db.chats.CreateGroup(ctx, u[0], "Поход", []int64{u[2], u[0], u[1], u[2]})
		chatMust(t, "CreateGroup", err)
		if c.Type != chat.TypeGroup || c.Title != "Поход" || c.OwnerID != u[0] || c.DirectUserLo != 0 {
			t.Errorf("group = %+v", c)
		}
		ids, err := db.members.IDs(ctx, c.ID)
		chatMust(t, "IDs", err)
		if !reflect.DeepEqual(ids, u) {
			t.Errorf("members = %v, want %v", ids, u)
		}

		alone, err := db.chats.CreateGroup(ctx, u[1], "Один", nil)
		chatMust(t, "CreateGroup alone", err)
		ids, err = db.members.IDs(ctx, alone.ID)
		chatMust(t, "IDs alone", err)
		if !reflect.DeepEqual(ids, []int64{u[1]}) {
			t.Errorf("alone members = %v", ids)
		}

		_, err = db.chats.CreateGroup(ctx, u[0], "Плохая", []int64{u[1], 9999})
		chatWantErr(t, "missing member", err, chat.ErrUserNotFound)
		_, err = db.chats.CreateGroup(ctx, 9999, "Плохая", nil)
		chatWantErr(t, "missing owner", err, chat.ErrUserNotFound)
		if n := chatCount(t, db, `SELECT count(*) FROM chats`); n != 2 {
			t.Errorf("chats = %d, want 2 (failed creations rolled back)", n)
		}
	})

	t.Run("GetAndGetForUpdate", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])
		m := chatFixtureText(t, db, g.ID, u[1])

		got, err := db.chats.Get(ctx, g.ID)
		chatMust(t, "Get", err)
		if got.LastMessageID != m.ID || got.Title != g.Title || !got.CreatedAt.Equal(g.CreatedAt) {
			t.Errorf("Get = %+v", got)
		}
		_, err = db.chats.Get(ctx, 9999)
		chatWantErr(t, "Get missing", err, chat.ErrChatNotFound)

		err = db.tx.WithinTx(ctx, func(ctx context.Context) error {
			locked, err := db.chats.GetForUpdate(ctx, g.ID)
			if err != nil {
				return err
			}
			if locked.ID != g.ID {
				t.Errorf("GetForUpdate id = %d", locked.ID)
			}
			_, err = db.chats.GetForUpdate(ctx, 9999)
			chatWantErr(t, "GetForUpdate missing", err, chat.ErrChatNotFound)
			return nil
		})
		chatMust(t, "WithinTx", err)
	})

	t.Run("Rename", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0])
		d := chatFixtureDirect(t, db, u[0], u[1])

		chatMust(t, "Rename", db.chats.Rename(ctx, g.ID, "Настолки"))
		got, err := db.chats.Get(ctx, g.ID)
		chatMust(t, "Get", err)
		if got.Title != "Настолки" {
			t.Errorf("title = %q", got.Title)
		}
		chatWantErr(t, "rename direct", db.chats.Rename(ctx, d.ID, "x"), chat.ErrGroupOnly)
		chatWantErr(t, "rename missing", db.chats.Rename(ctx, 9999, "x"), chat.ErrChatNotFound)
	})

	t.Run("ListViewsDirectVisibility", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		d := chatFixtureDirect(t, db, u[0], u[1])

		mine, _, err := db.chats.ListViews(ctx, u[0], nil, 10)
		chatMust(t, "ListViews creator", err)
		if len(mine) != 1 || mine[0].Chat.ID != d.ID || mine[0].LastMessage != nil {
			t.Fatalf("creator sees %+v", mine)
		}
		if p := mine[0].Peer; p == nil || p.ID != u[1] || p.Name != "user2" || p.Login == "" ||
			p.Email == "" || p.PasswordHash != "" || p.CreatedAt.IsZero() {
			t.Errorf("peer = %+v", p)
		}
		theirs, next, err := db.chats.ListViews(ctx, u[1], nil, 10)
		chatMust(t, "ListViews peer", err)
		if len(theirs) != 0 || next != nil {
			t.Errorf("peer sees empty direct chat: %+v", theirs)
		}
		// Участник по id получает и скрытый из списка чат.
		v, err := db.chats.GetView(ctx, d.ID, u[1])
		chatMust(t, "GetView hidden", err)
		if v.Peer == nil || v.Peer.ID != u[0] || v.MemberCount != 2 {
			t.Errorf("GetView hidden = %+v", v)
		}

		m := chatFixtureText(t, db, d.ID, u[0])
		theirs, _, err = db.chats.ListViews(ctx, u[1], nil, 10)
		chatMust(t, "ListViews peer after message", err)
		if len(theirs) != 1 || theirs[0].UnreadCount != 1 || theirs[0].LastMessage == nil ||
			theirs[0].LastMessage.ID != m.ID || theirs[0].Peer.ID != u[0] {
			t.Errorf("peer after message sees %+v", theirs)
		}

		_, err = db.chats.GetView(ctx, d.ID, 9999)
		chatWantErr(t, "GetView non-member", err, chat.ErrChatNotFound)
		_, err = db.chats.GetView(ctx, 9999, u[0])
		chatWantErr(t, "GetView missing", err, chat.ErrChatNotFound)
		_, _, err = db.chats.ListViews(ctx, u[0], nil, 0)
		chatWantErr(t, "ListViews limit 0", err, field.ErrInvalid)
	})

	t.Run("ViewCounters", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 3) // u[0] смотрит
		g := chatFixtureGroup(t, db, u[0], u[1], u[2])

		b1 := chatFixtureText(t, db, g.ID, u[1])
		chatFixtureText(t, db, g.ID, u[1])
		_, err := db.messages.InsertSystem(ctx, g.ID, u[2], chat.SystemEvent{Type: chat.EventCallEnded, DurationSec: 60})
		chatMust(t, "InsertSystem", err)
		own := chatFixtureText(t, db, g.ID, u[0])
		last, _, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[2], Text: "ответ", ReplyToID: b1.ID})
		chatMust(t, "InsertText reply", err)
		_, err = db.reactions.Set(ctx, last.ID, u[1], chat.EmojiFire)
		chatMust(t, "Set reaction", err)
		_, err = db.members.AdvanceRead(ctx, g.ID, u[1], own.ID)
		chatMust(t, "AdvanceRead", err)

		views, _, err := db.chats.ListViews(ctx, u[0], nil, 10)
		chatMust(t, "ListViews", err)
		if len(views) != 1 {
			t.Fatalf("views = %d", len(views))
		}
		v := views[0]
		// Чужие: два текста u[1], системное u[2], ответ u[2]; своё не считается.
		if v.UnreadCount != 4 || v.MyLastReadMessageID != 0 || v.OthersLastReadMessageID != own.ID ||
			v.MemberCount != 3 || v.Peer != nil || v.Chat.LastMessageID != last.ID {
			t.Errorf("view = %+v", v)
		}
		lm := v.LastMessage
		if lm == nil || lm.ID != last.ID || lm.ReplyTo == nil || lm.ReplyTo.MessageID != b1.ID ||
			lm.ReplyTo.AuthorID != u[1] || lm.ReplyTo.Text != "текст" {
			t.Fatalf("last message = %+v", lm)
		}
		if !reflect.DeepEqual(lm.Reactions, []chat.ReactionGroup{{Emoji: chat.EmojiFire, UserIDs: []int64{u[1]}}}) {
			t.Errorf("last message reactions = %+v", lm.Reactions)
		}

		_, err = db.members.AdvanceRead(ctx, g.ID, u[0], own.ID)
		chatMust(t, "AdvanceRead me", err)
		v, err = db.chats.GetView(ctx, g.ID, u[0])
		chatMust(t, "GetView", err)
		if v.UnreadCount != 1 || v.MyLastReadMessageID != own.ID || v.LastMessage == nil || len(v.LastMessage.Reactions) != 1 {
			t.Errorf("after read: %+v", v)
		}
		// Для u[1] максимум чужих указателей — u[0].
		v, err = db.chats.GetView(ctx, g.ID, u[1])
		chatMust(t, "GetView u1", err)
		if v.OthersLastReadMessageID != own.ID || v.UnreadCount != 1 {
			t.Errorf("u1 view: others %d unread %d", v.OthersLastReadMessageID, v.UnreadCount)
		}
	})

	t.Run("ListViewsOrderAndPaging", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 6)
		me := u[0]

		// Пять пустых групп: у трёх одинаковое время создания с микросекундами —
		// порядок между ними по id, и курсор должен пройти их без потерь.
		empty := make([]chat.Chat, 0, 5)
		for range 5 {
			empty = append(empty, chatFixtureGroup(t, db, me))
		}
		same := time.Date(2026, 12, 11, 10, 0, 0, 123456000, time.UTC)
		_, err := db.pool.Raw().Exec(ctx, `UPDATE chats SET created_at = $1 WHERE id = ANY($2)`,
			same, []int64{empty[1].ID, empty[2].ID, empty[3].ID})
		chatMust(t, "set created_at", err)
		_, err = db.pool.Raw().Exec(ctx, `UPDATE chats SET created_at = $1 WHERE id = $2`, same.Add(time.Microsecond), empty[0].ID)
		chatMust(t, "set created_at", err)
		_, err = db.pool.Raw().Exec(ctx, `UPDATE chats SET created_at = $1 WHERE id = $2`, same.Add(-time.Microsecond), empty[4].ID)
		chatMust(t, "set created_at", err)

		// Четыре чата с сообщениями: порядок — по последнему сообщению.
		busy := make([]chat.Chat, 0, 4)
		for i := range 4 {
			busy = append(busy, chatFixtureDirect(t, db, me, u[i+1]))
		}
		chatFixtureText(t, db, busy[2].ID, me)
		chatFixtureText(t, db, busy[0].ID, u[1])
		chatFixtureText(t, db, busy[3].ID, me)
		chatFixtureText(t, db, busy[1].ID, u[2])
		chatFixtureText(t, db, busy[2].ID, u[3])
		// Пустой личный чат, созданный собеседником, мне не виден.
		hidden := chatFixtureDirect(t, db, u[5], me)

		want := []int64{
			empty[0].ID, empty[3].ID, empty[2].ID, empty[1].ID, empty[4].ID,
			busy[2].ID, busy[1].ID, busy[3].ID, busy[0].ID,
		}
		all, next, err := db.chats.ListViews(ctx, me, nil, 100)
		chatMust(t, "ListViews all", err)
		if got := chatViewIDs(all); !reflect.DeepEqual(got, want) || next != nil {
			t.Fatalf("order = %v, want %v (next %v; hidden %d)", got, want, next, hidden.ID)
		}

		for _, limit := range []int{1, 2, 3, 4, 9} {
			var (
				got    []int64
				cursor *chat.ListCursor
				pages  int
			)
			for {
				page, next, err := db.chats.ListViews(ctx, me, cursor, limit)
				chatMust(t, "ListViews page", err)
				got = append(got, chatViewIDs(page)...)
				pages++
				if next == nil {
					break
				}
				if len(page) != limit {
					t.Errorf("limit %d: page of %d with next cursor", limit, len(page))
				}
				cursor = next
				if pages > 20 {
					t.Fatal("paging does not terminate")
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("limit %d: walked %v, want %v", limit, got, want)
			}
		}
	})
}

func chatViewIDs(views []chat.View) []int64 {
	ids := make([]int64, 0, len(views))
	for _, v := range views {
		ids = append(ids, v.Chat.ID)
	}
	return ids
}

var errChatTestRollback = errors.New("rollback")

func TestChatTransactor(t *testing.T) {
	db := newChatDB(t)

	t.Run("RollbackAcrossRepos", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)

		err := db.tx.WithinTx(ctx, func(ctx context.Context) error {
			g, err := db.chats.CreateGroup(ctx, u[0], "Откат", []int64{u[1]})
			if err != nil {
				return err
			}
			if _, err := db.messages.InsertSystem(ctx, g.ID, u[0], chat.SystemEvent{Type: chat.EventGroupCreated}); err != nil {
				return err
			}
			if err := db.members.CatchUp(ctx, g.ID, []int64{u[0], u[1]}); err != nil {
				return err
			}
			return errChatTestRollback
		})
		chatWantErr(t, "WithinTx", err, errChatTestRollback)
		if n := chatCount(t, db, `SELECT (SELECT count(*) FROM chats) + (SELECT count(*) FROM messages) + (SELECT count(*) FROM chat_members)`); n != 0 {
			t.Errorf("%d rows left after rollback", n)
		}
	})

	t.Run("CommitAcrossRepos", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)

		var g chat.Chat
		var sys chat.Message
		err := db.tx.WithinTx(ctx, func(ctx context.Context) error {
			var err error
			if g, err = db.chats.CreateGroup(ctx, u[0], "Фиксация", []int64{u[1]}); err != nil {
				return err
			}
			if sys, err = db.messages.InsertSystem(ctx, g.ID, u[0], chat.SystemEvent{Type: chat.EventMembersAdded, UserIDs: []int64{u[1]}}); err != nil {
				return err
			}
			// Неудачная вложенная операция откатывает только свою точку сохранения.
			if _, err := db.members.Add(ctx, g.ID, []int64{9999}); !errors.Is(err, chat.ErrUserNotFound) {
				t.Errorf("nested Add: %v", err)
			}
			return db.members.CatchUp(ctx, g.ID, []int64{u[0], u[1]})
		})
		chatMust(t, "WithinTx", err)
		for _, id := range u {
			m, err := db.members.Get(ctx, g.ID, id)
			chatMust(t, "member", err)
			if m.LastReadMessageID != sys.ID {
				t.Errorf("member %d pointer = %d, want %d", id, m.LastReadMessageID, sys.ID)
			}
		}
		v, err := db.chats.GetView(ctx, g.ID, u[1])
		chatMust(t, "GetView", err)
		if v.UnreadCount != 0 || v.LastMessage == nil || v.LastMessage.ID != sys.ID {
			t.Errorf("view after commit = %+v", v)
		}
	})
}
