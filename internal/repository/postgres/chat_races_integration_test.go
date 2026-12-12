//go:build integration

package postgres_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

// chatRaceRounds — сколько раз повторяется каждая гонка: окно гонки узкое,
// одного прогона мало, чтобы поймать ошибку.
const chatRaceRounds = 20

// chatParallel запускает n функций одновременно (после общего старта) и ждёт их.
func chatParallel(n int, fn func(i int)) {
	var (
		wg    sync.WaitGroup
		start = make(chan struct{})
	)
	for i := range n {
		wg.Go(func() {
			<-start
			fn(i)
		})
	}
	close(start)
	wg.Wait()
}

func TestChatRaces(t *testing.T) {
	db := newChatDB(t)

	t.Run("SameClientIDSameChat", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])

		for round := range chatRaceRounds {
			in := chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "гонка", ClientID: chatFixtureClientID(byte(round))}
			var (
				msgs    [2]chat.Message
				created [2]bool
				errs    [2]error
			)
			chatParallel(2, func(i int) {
				msgs[i], created[i], errs[i] = db.messages.InsertText(ctx, in)
			})
			for i, err := range errs {
				chatMust(t, "InsertText", err)
				if msgs[i].ID != msgs[0].ID {
					t.Fatalf("round %d: different messages %d and %d", round, msgs[0].ID, msgs[i].ID)
				}
			}
			if created[0] == created[1] {
				t.Fatalf("round %d: created = %v, want exactly one true", round, created)
			}
		}
		if n := chatCount(t, db, `SELECT count(*) FROM messages`); n != chatRaceRounds {
			t.Errorf("messages = %d, want %d", n, chatRaceRounds)
		}
	})

	t.Run("SameClientIDTwoChats", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		chats := []chat.Chat{chatFixtureGroup(t, db, u[0], u[1]), chatFixtureGroup(t, db, u[0], u[1])}

		for round := range chatRaceRounds {
			cid := chatFixtureClientID(byte(round))
			var errs [2]error
			chatParallel(2, func(i int) {
				_, _, errs[i] = db.messages.InsertText(ctx, chat.NewText{ChatID: chats[i].ID, AuthorID: u[0], Text: "гонка", ClientID: cid})
			})
			ok, conflict := 0, 0
			for _, err := range errs {
				switch {
				case err == nil:
					ok++
				case errors.Is(err, chat.ErrIdempotencyConflict):
					conflict++
				default:
					t.Fatalf("round %d: unexpected error %v", round, err)
				}
			}
			if ok != 1 || conflict != 1 {
				t.Fatalf("round %d: ok=%d conflict=%d, want 1 and 1", round, ok, conflict)
			}
		}
		if n := chatCount(t, db, `SELECT count(*) FROM messages`); n != chatRaceRounds {
			t.Errorf("messages = %d, want %d", n, chatRaceRounds)
		}
	})

	t.Run("OpenDirectBothSides", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2*chatRaceRounds)

		for round := range chatRaceRounds {
			a, b := u[2*round], u[2*round+1]
			pairs := [][2]int64{{a, b}, {b, a}, {a, b}, {b, a}}
			var (
				chats   [4]chat.Chat
				created [4]bool
				errs    [4]error
			)
			chatParallel(len(pairs), func(i int) {
				chats[i], created[i], errs[i] = db.chats.OpenDirect(ctx, pairs[i][0], pairs[i][1])
			})
			createdN := 0
			for i, err := range errs {
				chatMust(t, "OpenDirect", err)
				if chats[i].ID != chats[0].ID {
					t.Fatalf("round %d: different chats", round)
				}
				if created[i] {
					createdN++
				}
			}
			if createdN != 1 {
				t.Fatalf("round %d: created %d times, want 1", round, createdN)
			}
			ids, err := db.members.IDs(ctx, chats[0].ID)
			chatMust(t, "IDs", err)
			if len(ids) != 2 {
				t.Fatalf("round %d: members %v", round, ids)
			}
		}
		if n := chatCount(t, db, `SELECT count(*) FROM chats`); n != chatRaceRounds {
			t.Errorf("chats = %d, want %d", n, chatRaceRounds)
		}
	})

	t.Run("AdvanceReadConcurrently", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)
		g := chatFixtureGroup(t, db, u[0], u[1])
		ids := make([]int64, 0, 10)
		for range 10 {
			ids = append(ids, chatFixtureText(t, db, g.ID, u[0]).ID)
		}

		for round := range chatRaceRounds {
			_, err := db.pool.Raw().Exec(ctx, `UPDATE chat_members SET last_read_message_id = 0 WHERE chat_id = $1`, g.ID)
			chatMust(t, "reset pointer", err)
			order := slices.Clone(ids)
			// Разный порядок значений в разных раундах.
			for i := range order {
				j := (i*7 + round) % len(order)
				order[i], order[j] = order[j], order[i]
			}
			chatParallel(len(order), func(i int) {
				if _, err := db.members.AdvanceRead(ctx, g.ID, u[1], order[i]); err != nil {
					t.Errorf("AdvanceRead: %v", err)
				}
			})
			m, err := db.members.Get(ctx, g.ID, u[1])
			chatMust(t, "Get", err)
			if m.LastReadMessageID != ids[len(ids)-1] {
				t.Fatalf("round %d: pointer = %d, want max %d", round, m.LastReadMessageID, ids[len(ids)-1])
			}
		}
	})

	t.Run("SendersAndAfterReader", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		const senders, perSender = 8, 25
		u := chatFixtureNUsers(t, db, senders)
		g := chatFixtureGroup(t, db, u[0], u[1:]...)

		var (
			sent   = make(chan int64, senders*perSender)
			done   = make(chan struct{})
			seen   []int64
			readWG sync.WaitGroup
		)
		// Читатель догружает историю курсором after, как клиент после
		// переподключения: если бы id становились видимыми не по порядку,
		// курсор перескочил бы через ещё не зафиксированное сообщение.
		readWG.Go(func() {
			var cursor int64
			read := func() bool {
				page, err := db.messages.History(ctx, g.ID, chat.HistoryQuery{After: &cursor, Limit: chat.HistoryMaxLimit})
				if err != nil {
					t.Errorf("History: %v", err)
					return false
				}
				for _, m := range page.Items {
					seen = append(seen, m.ID)
					cursor = m.ID
				}
				return len(page.Items) > 0
			}
			for {
				select {
				case <-done:
					for read() {
					}
					return
				default:
					read()
				}
			}
		})
		chatParallel(senders, func(i int) {
			for range perSender {
				m, _, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[i], Text: "поток"})
				if err != nil {
					t.Errorf("InsertText: %v", err)
					return
				}
				sent <- m.ID
			}
		})
		close(done)
		readWG.Wait()
		close(sent)

		var all []int64
		for id := range sent {
			all = append(all, id)
		}
		slices.Sort(all)
		if !slices.Equal(seen, all) {
			t.Fatalf("reader saw %d messages, sent %d; skipped or reordered ids", len(seen), len(all))
		}
		c, err := db.chats.Get(ctx, g.ID)
		chatMust(t, "Get chat", err)
		if c.LastMessageID != all[len(all)-1] {
			t.Errorf("last_message_id = %d, want max id %d", c.LastMessageID, all[len(all)-1])
		}
	})

	t.Run("RemoveVsTransfer", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)

		for round := range chatRaceRounds {
			g := chatFixtureGroup(t, db, u[0], u[1])
			var errs [2]error
			chatParallel(2, func(i int) {
				if i == 0 {
					_, errs[0] = db.members.Remove(ctx, g.ID, u[1])
				} else {
					errs[1] = db.members.TransferOwnership(ctx, g.ID, u[1])
				}
			})
			// Ровно одна операция проходит; вторая видит её результат.
			removed := errs[0] == nil && errors.Is(errs[1], chat.ErrNotMember)
			transferred := errs[1] == nil && errors.Is(errs[0], chat.ErrOwnerMustTransfer)
			if !removed && !transferred {
				t.Fatalf("round %d: remove=%v transfer=%v", round, errs[0], errs[1])
			}
			c, err := db.chats.Get(ctx, g.ID)
			chatMust(t, "Get", err)
			if _, err := db.members.Get(ctx, g.ID, c.OwnerID); err != nil {
				t.Fatalf("round %d: owner %d is not a member: %v", round, c.OwnerID, err)
			}
		}
	})

	t.Run("SoleOwnerLeaveVsAdd", func(t *testing.T) {
		db.reset(t)
		ctx := chatCtx(t)
		u := chatFixtureNUsers(t, db, 2)

		deletedRounds, addedRounds := 0, 0
		for round := range chatRaceRounds {
			g := chatFixtureGroup(t, db, u[0])
			chatFixtureText(t, db, g.ID, u[0])
			var (
				deleted bool
				errs    [2]error
			)
			chatParallel(2, func(i int) {
				if i == 0 {
					deleted, errs[0] = db.members.Remove(ctx, g.ID, u[0])
				} else {
					_, errs[1] = db.members.Add(ctx, g.ID, []int64{u[1]})
				}
			})
			// Либо группа удалена и добавление не нашло чат, либо добавление
			// прошло и выход получил «сначала передайте».
			switch {
			case errs[0] == nil && deleted && errors.Is(errs[1], chat.ErrChatNotFound):
				deletedRounds++
				_, err := db.chats.Get(ctx, g.ID)
				chatWantErr(t, "Get deleted", err, chat.ErrChatNotFound)
				if n := chatCount(t, db, `SELECT count(*) FROM chat_members WHERE chat_id = $1`, g.ID); n != 0 {
					t.Fatalf("round %d: members of deleted group = %d", round, n)
				}
			case errs[1] == nil && !deleted && errors.Is(errs[0], chat.ErrOwnerMustTransfer):
				addedRounds++
				ids, err := db.members.IDs(ctx, g.ID)
				chatMust(t, "IDs", err)
				if !slices.Equal(ids, []int64{u[0], u[1]}) {
					t.Fatalf("round %d: members = %v, want owner and the added user", round, ids)
				}
			default:
				t.Fatalf("round %d: remove=(%v, %v) add=%v", round, deleted, errs[0], errs[1])
			}
		}
		t.Logf("group deleted %d times, member added %d times", deletedRounds, addedRounds)
	})
}
