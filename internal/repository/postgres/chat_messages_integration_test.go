//go:build integration

package postgres_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
)

func TestChatMessageRepo(t *testing.T) {
	db := newChatDB(t)

	t.Run("InsertTextAndGet", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])
		cid := chatFixtureClientID(1)

		m, created, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "Привет", ClientID: cid})
		chatMust(t, "InsertText", err)
		if !created || m.ID == 0 || m.ChatID != g.ID || m.AuthorID != u[0] || m.Kind != chat.KindText ||
			m.Text != "Привет" || m.ClientID != cid || m.ReplyToID != 0 || m.ReplyTo != nil || m.System != nil ||
			m.CreatedAt.IsZero() || m.Reactions == nil || len(m.Reactions) != 0 {
			t.Errorf("inserted = %+v created=%v", m, created)
		}
		got, err := db.messages.Get(ctx, m.ID)
		chatMust(t, "Get", err)
		if !reflect.DeepEqual(got, m) {
			t.Errorf("Get = %+v, want %+v", got, m)
		}
		c, err := db.chats.Get(ctx, g.ID)
		chatMust(t, "Get chat", err)
		if c.LastMessageID != m.ID {
			t.Errorf("last_message_id = %d, want %d", c.LastMessageID, m.ID)
		}

		// Без client_id — NULL в базе, таких сообщений сколько угодно.
		for range 2 {
			plain, created, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "без id"})
			chatMust(t, "InsertText without client_id", err)
			if !created || !plain.ClientID.IsZero() {
				t.Errorf("plain = %+v created=%v", plain, created)
			}
		}
		if n := chatCount(t, db, `SELECT count(*) FROM messages WHERE client_id IS NULL`); n != 2 {
			t.Errorf("messages with NULL client_id = %d, want 2", n)
		}

		_, err = db.messages.Get(ctx, 9999)
		chatWantErr(t, "Get missing", err, chat.ErrMessageNotFound)
		_, _, err = db.messages.InsertText(ctx, chat.NewText{ChatID: 9999, AuthorID: u[0], Text: "x"})
		chatWantErr(t, "InsertText missing chat", err, chat.ErrChatNotFound)
		_, err = db.messages.InsertSystem(ctx, 9999, u[0], chat.SystemEvent{Type: chat.EventMemberLeft})
		chatWantErr(t, "InsertSystem missing chat", err, chat.ErrChatNotFound)
	})

	t.Run("Idempotency", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])
		other := chatFixtureGroup(t, db, u[0], u[1])
		target := chatFixtureText(t, db, g.ID, u[1])
		cid := chatFixtureClientID(2)
		in := chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "один раз", ReplyToID: target.ID, ClientID: cid}

		first, created, err := db.messages.InsertText(ctx, in)
		chatMust(t, "first", err)
		if !created {
			t.Fatal("first send must create")
		}
		_, err = db.reactions.Set(ctx, first.ID, u[1], chat.EmojiHeart)
		chatMust(t, "Set", err)

		again, created, err := db.messages.InsertText(ctx, in)
		chatMust(t, "repeat", err)
		if created || again.ID != first.ID || again.ReplyTo == nil || again.ReplyTo.MessageID != target.ID ||
			len(again.Reactions) != 1 || again.Reactions[0].Emoji != chat.EmojiHeart {
			t.Errorf("repeat = %+v created=%v", again, created)
		}
		// Повтор с другим текстом — всё равно прежнее сообщение.
		changed := in
		changed.Text = "другой"
		again, created, err = db.messages.InsertText(ctx, changed)
		chatMust(t, "repeat with other text", err)
		if created || again.ID != first.ID || again.Text != "один раз" {
			t.Errorf("repeat with other text = %+v created=%v", again, created)
		}

		elsewhere := in
		elsewhere.ChatID, elsewhere.ReplyToID = other.ID, 0
		_, _, err = db.messages.InsertText(ctx, elsewhere)
		chatWantErr(t, "same client_id in another chat", err, chat.ErrIdempotencyConflict)

		// Тот же client_id у другого автора — другое сообщение.
		byOther := in
		byOther.AuthorID, byOther.ReplyToID = u[1], 0
		m, created, err := db.messages.InsertText(ctx, byOther)
		chatMust(t, "other author", err)
		if !created || m.ID == first.ID {
			t.Errorf("other author: %+v created=%v", m, created)
		}
		if n := chatCount(t, db, `SELECT count(*) FROM messages`); n != 3 {
			t.Errorf("messages = %d, want 3", n)
		}
	})

	t.Run("Reply", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])
		other := chatFixtureGroup(t, db, u[0], u[1])
		target := chatFixtureText(t, db, g.ID, u[1])
		foreign := chatFixtureText(t, db, other.ID, u[1])
		sys, err := db.messages.InsertSystem(ctx, g.ID, u[0], chat.SystemEvent{Type: chat.EventGroupCreated})
		chatMust(t, "InsertSystem", err)

		reply, _, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "ответ", ReplyToID: target.ID})
		chatMust(t, "reply", err)
		want := &chat.Quote{MessageID: target.ID, AuthorID: u[1], Text: "текст"}
		if reply.ReplyToID != target.ID || !reflect.DeepEqual(reply.ReplyTo, want) {
			t.Errorf("reply = %+v", reply)
		}
		got, err := db.messages.Get(ctx, reply.ID)
		chatMust(t, "Get reply", err)
		if !reflect.DeepEqual(got.ReplyTo, want) {
			t.Errorf("Get reply quote = %+v", got.ReplyTo)
		}

		for name, id := range map[string]int64{"other chat": foreign.ID, "system": sys.ID, "missing": 9999} {
			_, _, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "x", ReplyToID: id})
			chatWantErr(t, "reply to "+name, err, chat.ErrReplyNotFound)
		}
	})

	t.Run("SystemEventRoundTrip", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 3)
		g := chatFixtureGroup(t, db, u[0], u[1], u[2])

		cases := []struct {
			ev   chat.SystemEvent
			json string
		}{
			{chat.SystemEvent{Type: chat.EventGroupCreated}, `{}`},
			{chat.SystemEvent{Type: chat.EventMembersAdded, UserIDs: []int64{u[1], u[2]}}, `{"user_ids":[2,3]}`},
			{chat.SystemEvent{Type: chat.EventMemberRemoved, UserID: u[2]}, `{"user_id":3}`},
			{chat.SystemEvent{Type: chat.EventMemberLeft}, `{}`},
			{chat.SystemEvent{Type: chat.EventGroupRenamed, Title: "Настолки"}, `{"title":"Настолки"}`},
			{chat.SystemEvent{Type: chat.EventOwnerChanged, UserID: u[1]}, `{"user_id":2}`},
			{chat.SystemEvent{Type: chat.EventCallEnded, DurationSec: 0}, `{"duration_sec":0}`},
			{chat.SystemEvent{Type: chat.EventCallEnded, DurationSec: 754}, `{"duration_sec":754}`},
			{chat.SystemEvent{Type: chat.EventCallMissed, MissedReason: chat.MissedNoAnswer}, `{"reason":"no_answer"}`},
		}
		for _, tc := range cases {
			m, err := db.messages.InsertSystem(ctx, g.ID, u[0], tc.ev)
			chatMust(t, "InsertSystem "+string(tc.ev.Type), err)
			if m.Kind != chat.KindSystem || m.AuthorID != u[0] || m.Text != "" || !m.ClientID.IsZero() ||
				m.System == nil || !reflect.DeepEqual(*m.System, tc.ev) {
				t.Errorf("%s: inserted %+v (system %+v)", tc.ev.Type, m, m.System)
			}
			got, err := db.messages.Get(ctx, m.ID)
			chatMust(t, "Get", err)
			if got.System == nil || !reflect.DeepEqual(*got.System, tc.ev) {
				t.Errorf("%s: read back %+v, want %+v", tc.ev.Type, got.System, tc.ev)
			}
			if n := chatCount(t, db, `SELECT count(*) FROM messages WHERE id = $1 AND system_payload = $2::jsonb`, m.ID, tc.json); n != 1 {
				t.Errorf("%s: system_payload differs from %s", tc.ev.Type, tc.json)
			}
			c, err := db.chats.Get(ctx, g.ID)
			chatMust(t, "Get chat", err)
			if c.LastMessageID != m.ID {
				t.Errorf("%s: last_message_id = %d, want %d", tc.ev.Type, c.LastMessageID, m.ID)
			}
		}
	})

	t.Run("History", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])
		other := chatFixtureGroup(t, db, u[0], u[1])

		// Десять сообщений, вперемешку с сообщениями другого чата: id в чате не подряд.
		ids := make([]int64, 0, 10)
		for i := range 10 {
			ids = append(ids, chatFixtureText(t, db, g.ID, u[i%2]).ID)
			chatFixtureText(t, db, other.ID, u[0])
		}
		// Реакции сообщений страницы приходят вместе с ней.
		_, err := db.reactions.Set(ctx, ids[8], u[0], chat.EmojiJoy)
		chatMust(t, "Set", err)

		ptr := func(v int64) *int64 { return &v }
		tests := []struct {
			name             string
			q                chat.HistoryQuery
			want             []int64
			before, hasAfter bool
		}{
			{"latest 3", chat.HistoryQuery{Limit: 3}, ids[7:], true, false},
			{"latest all", chat.HistoryQuery{Limit: 20}, ids, false, false},
			{"latest default limit", chat.HistoryQuery{}, ids, false, false},
			{"latest over max", chat.HistoryQuery{Limit: 1000}, ids, false, false},
			{"before middle", chat.HistoryQuery{Before: ptr(ids[5]), Limit: 3}, ids[2:5], true, true},
			{"before reaching start", chat.HistoryQuery{Before: ptr(ids[3]), Limit: 3}, ids[:3], false, true},
			{"before first", chat.HistoryQuery{Before: ptr(ids[0]), Limit: 3}, nil, false, true},
			{"after middle", chat.HistoryQuery{After: ptr(ids[5]), Limit: 3}, ids[6:9], true, true},
			{"after reaching end", chat.HistoryQuery{After: ptr(ids[6]), Limit: 3}, ids[7:], true, false},
			{"after zero", chat.HistoryQuery{After: ptr(0), Limit: 3}, ids[:3], false, true},
			{"after last", chat.HistoryQuery{After: ptr(ids[9]), Limit: 3}, nil, true, false},
			{"around middle", chat.HistoryQuery{Around: ptr(ids[5]), Limit: 4}, ids[4:8], true, true},
			{"around odd limit", chat.HistoryQuery{Around: ptr(ids[5]), Limit: 5}, ids[3:8], true, true},
			{"around near start", chat.HistoryQuery{Around: ptr(ids[1]), Limit: 6}, ids[:5], false, true},
			{"around near end", chat.HistoryQuery{Around: ptr(ids[9]), Limit: 4}, ids[8:], true, false},
			{"around zero", chat.HistoryQuery{Around: ptr(0), Limit: 4}, ids[:2], false, true},
			{"around limit 1", chat.HistoryQuery{Around: ptr(ids[5]), Limit: 1}, ids[5:6], true, true},
		}
		for _, tt := range tests {
			page, err := db.messages.History(ctx, g.ID, tt.q)
			chatMust(t, tt.name, err)
			got := chatMessageIDs(page.Items)
			want := tt.want
			if want == nil {
				want = []int64{}
			}
			if !reflect.DeepEqual(got, want) || page.HasMoreBefore != tt.before || page.HasMoreAfter != tt.hasAfter {
				t.Errorf("%s: items %v before=%v after=%v; want %v before=%v after=%v",
					tt.name, got, page.HasMoreBefore, page.HasMoreAfter, want, tt.before, tt.hasAfter)
			}
			for _, m := range page.Items {
				if m.ChatID != g.ID || m.Reactions == nil {
					t.Errorf("%s: bad item %+v", tt.name, m)
				}
				if m.ID == ids[8] && (len(m.Reactions) != 1 || m.Reactions[0].Emoji != chat.EmojiJoy) {
					t.Errorf("%s: reactions of %d = %+v", tt.name, m.ID, m.Reactions)
				}
			}
		}

		withReply, _, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[1], Text: "ответ", ReplyToID: ids[2]})
		chatMust(t, "reply", err)
		page, err := db.messages.History(ctx, g.ID, chat.HistoryQuery{Limit: 1})
		chatMust(t, "History with reply", err)
		if len(page.Items) != 1 || page.Items[0].ID != withReply.ID || page.Items[0].ReplyTo == nil ||
			page.Items[0].ReplyTo.MessageID != ids[2] {
			t.Errorf("history reply = %+v", page.Items)
		}

		_, err = db.messages.History(ctx, g.ID, chat.HistoryQuery{Before: ptr(5), After: ptr(1)})
		chatWantErr(t, "two cursors", err, field.ErrInvalid)
		_, err = db.messages.History(ctx, 9999, chat.HistoryQuery{})
		chatWantErr(t, "missing chat", err, chat.ErrChatNotFound)

		empty := chatFixtureGroup(t, db, u[0])
		page, err = db.messages.History(ctx, empty.ID, chat.HistoryQuery{})
		chatMust(t, "empty chat", err)
		if len(page.Items) != 0 || page.Items == nil || page.HasMoreBefore || page.HasMoreAfter {
			t.Errorf("empty chat page = %+v", page)
		}
	})

	// Сообщения, зафиксированные между запросами History, не дают ложного
	// HasMoreAfter=false: last_message_id читается после страницы. Хук
	// вставляет сообщения детерминированно перед первым запросом History —
	// если last_message_id прочитать до страницы, тест падает.
	t.Run("HasMoreAfterWithCommitBetweenQueries", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])
		empty := chatFixtureGroup(t, db, u[0], u[1])
		first := chatFixtureText(t, db, g.ID, u[0])

		var inserted []int64
		insertOnce := func(chatID int64, n int) {
			fired := false
			postgres.SetChatHistoryTestHook(func() {
				if fired {
					return
				}
				fired = true
				for range n {
					inserted = append(inserted, chatFixtureText(t, db, chatID, u[1]).ID)
				}
			})
		}
		t.Cleanup(func() { postgres.SetChatHistoryTestHook(nil) })

		zero := int64(0)
		insertOnce(g.ID, 2)
		page, err := db.messages.History(ctx, g.ID, chat.HistoryQuery{After: &zero, Limit: 2})
		chatMust(t, "History after", err)
		if got := chatMessageIDs(page.Items); !reflect.DeepEqual(got, []int64{first.ID, inserted[0]}) || !page.HasMoreAfter {
			t.Errorf("after: items %v has_more_after=%v; want [%d %d] true", got, page.HasMoreAfter, first.ID, inserted[0])
		}

		inserted = nil
		insertOnce(empty.ID, 1)
		page, err = db.messages.History(ctx, empty.ID, chat.HistoryQuery{Limit: 2})
		chatMust(t, "History latest", err)
		if got := chatMessageIDs(page.Items); !reflect.DeepEqual(got, inserted) || page.HasMoreAfter {
			t.Errorf("latest: items %v has_more_after=%v; want %v false", got, page.HasMoreAfter, inserted)
		}
	})

	t.Run("InsideTransaction", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])
		// Вставки внутри WithinTx — точки сохранения той же транзакции.
		err := db.tx.WithinTx(ctx, func(ctx context.Context) error {
			if _, err := db.chats.GetForUpdate(ctx, g.ID); err != nil {
				return err
			}
			for range 3 {
				if _, _, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "в транзакции"}); err != nil {
					return err
				}
			}
			return nil
		})
		chatMust(t, "WithinTx", err)
		page, err := db.messages.History(ctx, g.ID, chat.HistoryQuery{})
		chatMust(t, "History", err)
		if len(page.Items) != 3 {
			t.Errorf("items = %d, want 3", len(page.Items))
		}
	})
}
