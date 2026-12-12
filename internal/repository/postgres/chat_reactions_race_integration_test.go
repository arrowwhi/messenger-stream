//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"sort"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
)

// nopPublisher — рассылка в никуда: здесь важны только ответы сценария.
type nopPublisher struct{}

func (nopPublisher) ToUser(context.Context, int64, realtime.Event) {}
func (nopPublisher) ToUserExcept(context.Context, int64, realtime.ConnID, realtime.Event) {
}
func (nopPublisher) ToUsers(context.Context, []int64, realtime.Event)           {}
func (nopPublisher) ToConn(context.Context, realtime.ConnID, realtime.Event)    {}
func (nopPublisher) ToConns(context.Context, []realtime.ConnID, realtime.Event) {}

// reactors — кто поставил реакции, по возрастанию id.
func reactors(groups []chat.ReactionGroup) []int64 {
	var ids []int64
	for _, g := range groups {
		ids = append(ids, g.UserIDs...)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// TestChatReactionsConcurrentSnapshots — N участников одновременно ставят
// реакцию на одно сообщение через сценарий. Строка сообщения блокируется в
// начале транзакции, поэтому изменения идут по очереди: снимки реакций в
// ответах образуют цепочку 1, 2, …, N, каждый следующий содержит предыдущий
// (зафиксированные раньше реакции не теряются), итог — все N.
func TestChatReactionsConcurrentSnapshots(t *testing.T) {
	db := newChatDB(t)
	ctx := chatCtx(t)
	svc, err := chatuc.NewService(chatuc.Deps{
		Chats: db.chats, Members: db.members, Messages: db.messages, Reactions: db.reactions,
		Tx: db.tx, Events: nopPublisher{},
	})
	chatMust(t, "NewService", err)

	const n = 8
	for round := range 5 {
		db.reset(t)
		u := chatFixtureNUsers(t, db, n)
		g := chatFixtureGroup(t, db, u[0], u[1:]...)
		msg, _, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "реакции"})
		chatMust(t, "InsertText", err)

		emojis := chat.Emojis
		snapshots := make([][]int64, n)
		errs := make([]error, n)
		chatParallel(n, func(i int) {
			res, err := svc.SetReaction(ctx, u[i], msg.ID, emojis[i%len(emojis)])
			snapshots[i], errs[i] = reactors(res.Reactions), err
		})
		for i, err := range errs {
			chatMust(t, "SetReaction", err)
			if !slices.Contains(snapshots[i], u[i]) {
				t.Fatalf("round %d: snapshot of user %d misses own reaction: %v", round, u[i], snapshots[i])
			}
		}
		sort.Slice(snapshots, func(i, j int) bool { return len(snapshots[i]) < len(snapshots[j]) })
		for k, snap := range snapshots {
			if len(snap) != k+1 {
				t.Fatalf("round %d: snapshot sizes are not 1..%d: %v", round, n, snapshots)
			}
			if k > 0 {
				for _, id := range snapshots[k-1] {
					if !slices.Contains(snap, id) {
						t.Fatalf("round %d: snapshot %v lost reaction of %d committed before it (%v)", round, snap, id, snapshots[k-1])
					}
				}
			}
		}
		final, err := db.reactions.ListByMessage(ctx, msg.ID)
		chatMust(t, "ListByMessage", err)
		if got := reactors(final); !slices.Equal(got, u) {
			t.Fatalf("round %d: final reactions %v, want %v", round, got, u)
		}
	}
}

func TestChatMessageGetForUpdate(t *testing.T) {
	db := newChatDB(t)
	ctx := chatCtx(t)
	u := chatFixtureNUsers(t, db, 2)
	g := chatFixtureGroup(t, db, u[0], u[1])
	msg, _, err := db.messages.InsertText(ctx, chat.NewText{ChatID: g.ID, AuthorID: u[0], Text: "x"})
	chatMust(t, "InsertText", err)
	_, err = db.reactions.Set(ctx, msg.ID, u[1], chat.EmojiFire)
	chatMust(t, "Set", err)

	chatMust(t, "WithinTx", db.tx.WithinTx(ctx, func(ctx context.Context) error {
		got, err := db.messages.GetForUpdate(ctx, msg.ID)
		if err != nil {
			return err
		}
		if got.ID != msg.ID || got.Text != "x" || len(got.Reactions) != 1 {
			t.Errorf("GetForUpdate = %+v", got)
		}
		return nil
	}))
	if _, err := db.messages.GetForUpdate(ctx, msg.ID+1000); !errors.Is(err, chat.ErrMessageNotFound) {
		t.Errorf("missing message: %v, want ErrMessageNotFound", err)
	}
}
