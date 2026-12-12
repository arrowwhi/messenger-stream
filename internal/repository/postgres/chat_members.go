package postgres

import (
	"context"
	"fmt"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

// ChatMemberRepo — участники чатов и указатели прочтения (chat.MemberStore).
//
// Add, Remove и TransferOwnership первым шагом блокируют строку чата: иначе
// параллельные «удалить участника» и «передать ему группу» могли бы оставить
// владельца вне группы.
type ChatMemberRepo struct {
	pool *Pool
}

// NewChatMemberRepo создаёт репозиторий участников.
func NewChatMemberRepo(pool *Pool) *ChatMemberRepo {
	return &ChatMemberRepo{pool: pool}
}

// List возвращает участников с профилями: владелец группы первым, далее по
// имени, затем по id.
func (r *ChatMemberRepo) List(ctx context.Context, chatID int64) ([]chat.MemberProfile, error) {
	const isOwner = "(c.type = 'group' AND c.owner_id = u.id)"
	sql, args, err := infrapg.Builder().
		Select("u.id", "u.login", "u.name", "u.email", "u.created_at", isOwner, "cm.joined_at").
		From("chat_members cm").
		Join("users u ON u.id = cm.user_id").
		Join("chats c ON c.id = cm.chat_id").
		Where(sq.Eq{"cm.chat_id": chatID}).
		OrderBy(isOwner+" DESC", "u.name", "u.id").
		ToSql()
	if err != nil {
		return nil, fmt.Errorf("build members query: %w", err)
	}
	rows, err := r.pool.Query(infrapg.WithQueryName(ctx, "chat.members_list"), sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query members: %w", err)
	}
	members, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (chat.MemberProfile, error) {
		var (
			u chatUserRow
			m chat.MemberProfile
		)
		if err := row.Scan(append(u.dest(), &m.IsOwner, &m.JoinedAt)...); err != nil {
			return m, err
		}
		m.User = *u.user()
		return m, nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan members: %w", err)
	}
	// У любого чата есть хотя бы один участник (владелец группы, пара личного).
	if len(members) == 0 {
		return nil, chat.ErrChatNotFound
	}
	return members, nil
}

// IDs возвращает id участников по возрастанию.
func (r *ChatMemberRepo) IDs(ctx context.Context, chatID int64) ([]int64, error) {
	sql, args, err := infrapg.Builder().
		Select(chatColUserID).From("chat_members").
		Where(sq.Eq{chatColChatID: chatID}).
		OrderBy(chatColUserID).
		ToSql()
	if err != nil {
		return nil, fmt.Errorf("build member ids query: %w", err)
	}
	rows, err := r.pool.Query(infrapg.WithQueryName(ctx, "chat.member_ids"), sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query member ids: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, fmt.Errorf("scan member ids: %w", err)
	}
	if len(ids) == 0 {
		return nil, chat.ErrChatNotFound
	}
	return ids, nil
}

// ChatIDs возвращает id чатов, где состоит пользователь, по возрастанию
// (индекс chat_members_user_id_idx). Нет чатов — пустой список без ошибки.
func (r *ChatMemberRepo) ChatIDs(ctx context.Context, userID int64) ([]int64, error) {
	sql, args, err := infrapg.Builder().
		Select(chatColChatID).From("chat_members").
		Where(sq.Eq{chatColUserID: userID}).
		OrderBy(chatColChatID).
		ToSql()
	if err != nil {
		return nil, fmt.Errorf("build user chat ids query: %w", err)
	}
	rows, err := r.pool.Query(infrapg.WithQueryName(ctx, "chat.user_chat_ids"), sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query user chat ids: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, fmt.Errorf("scan user chat ids: %w", err)
	}
	return ids, nil
}

// Get возвращает участие пользователя в чате.
func (r *ChatMemberRepo) Get(ctx context.Context, chatID, userID int64) (chat.Member, error) {
	var m chat.Member
	err := chatQueryRow(ctx, r.pool, "chat.member_get", infrapg.Builder().
		Select(chatColChatID, chatColUserID, "joined_at", "last_read_message_id").
		From("chat_members").
		Where(sq.Eq{chatColChatID: chatID, chatColUserID: userID}),
	).Scan(&m.ChatID, &m.UserID, &m.JoinedAt, &m.LastReadMessageID)
	if err != nil {
		return chat.Member{}, mapChatError("get member", err, chat.ErrNotMember)
	}
	return m, nil
}

// lockGroup блокирует строку чата и проверяет, что это группа.
func (r *ChatMemberRepo) lockGroup(ctx context.Context, chatID int64) (chat.Chat, error) {
	c, err := chatGet(ctx, r.pool, chatID, true)
	if err != nil {
		return chat.Chat{}, err
	}
	if !c.IsGroup() {
		return chat.Chat{}, chat.ErrGroupOnly
	}
	return c, nil
}

// Add добавляет участников в группу; указатель новичка — текущий
// last_message_id чата.
func (r *ChatMemberRepo) Add(ctx context.Context, chatID int64, userIDs []int64) ([]int64, error) {
	ids := chatUniqueIDs(userIDs, 0)
	var added []int64
	err := r.pool.InTx(ctx, func(ctx context.Context) error {
		// Транзакция может повториться: результаты прошлой попытки не в счёт.
		added = nil
		c, err := r.lockGroup(ctx, chatID)
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		rows, err := r.pool.Query(infrapg.WithQueryName(ctx, "chat.members_add"),
			`INSERT INTO chat_members (chat_id, user_id, last_read_message_id)
			SELECT $1, u, $3 FROM unnest($2::bigint[]) AS u
			ON CONFLICT (chat_id, user_id) DO NOTHING
			RETURNING user_id`,
			chatID, ids, c.LastMessageID)
		if err != nil {
			return mapChatError("add members", err, nil)
		}
		inserted, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return mapChatError("add members", err, nil)
		}
		got := make(map[int64]struct{}, len(inserted))
		for _, id := range inserted {
			got[id] = struct{}{}
		}
		for _, id := range ids {
			if _, ok := got[id]; ok {
				added = append(added, id)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if added == nil {
		added = []int64{}
	}
	return added, nil
}

// Remove удаляет участника группы (и «удалить», и «выйти»). Выход владельца,
// оставшегося единственным участником, удаляет группу: участники, сообщения и
// реакции уходят каскадом от строки chats. Число участников считается под
// блокировкой чата, поэтому параллельное Add либо успевает раньше (тогда
// ErrOwnerMustTransfer), либо ждёт и получает ErrChatNotFound.
func (r *ChatMemberRepo) Remove(ctx context.Context, chatID, userID int64) (bool, error) {
	var groupDeleted bool
	err := r.pool.InTx(ctx, func(ctx context.Context) error {
		// Транзакция может повториться: результат прошлой попытки не в счёт.
		groupDeleted = false
		c, err := r.lockGroup(ctx, chatID)
		if err != nil {
			return err
		}
		if c.IsOwner(userID) {
			return r.removeSoleOwner(ctx, chatID, &groupDeleted)
		}
		n, err := chatExec(ctx, r.pool, "chat.member_remove", infrapg.Builder().
			Delete("chat_members").
			Where(sq.Eq{chatColChatID: chatID, chatColUserID: userID}))
		if err != nil {
			return mapChatError("remove member", err, nil)
		}
		if n == 0 {
			return chat.ErrNotMember
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return groupDeleted, nil
}

// removeSoleOwner удаляет группу, если владелец в ней один; иначе —
// ErrOwnerMustTransfer. Вызывается под блокировкой строки чата.
func (r *ChatMemberRepo) removeSoleOwner(ctx context.Context, chatID int64, groupDeleted *bool) error {
	var members int64
	err := chatQueryRow(ctx, r.pool, "chat.members_count", infrapg.Builder().
		Select("count(*)").From("chat_members").
		Where(sq.Eq{chatColChatID: chatID}),
	).Scan(&members)
	if err != nil {
		return mapChatError("count members", err, nil)
	}
	if members > 1 {
		return chat.ErrOwnerMustTransfer
	}
	n, err := chatExec(ctx, r.pool, "chat.group_delete", infrapg.Builder().
		Delete("chats").
		Where(sq.Eq{"id": chatID}))
	if err != nil {
		return mapChatError("delete group", err, nil)
	}
	if n == 0 {
		return chat.ErrChatNotFound
	}
	*groupDeleted = true
	return nil
}

// TransferOwnership делает участника владельцем группы.
func (r *ChatMemberRepo) TransferOwnership(ctx context.Context, chatID, newOwnerID int64) error {
	return r.pool.InTx(ctx, func(ctx context.Context) error {
		if _, err := r.lockGroup(ctx, chatID); err != nil {
			return err
		}
		n, err := chatExec(ctx, r.pool, "chat.transfer_ownership", infrapg.Builder().
			Update("chats").
			Set("owner_id", newOwnerID).
			Where(sq.Eq{"id": chatID}).
			Where("EXISTS (SELECT 1 FROM chat_members WHERE chat_id = ? AND user_id = ?)", chatID, newOwnerID))
		if err != nil {
			return mapChatError("transfer ownership", err, nil)
		}
		if n == 0 {
			return chat.ErrNotMember
		}
		return nil
	})
}

// CatchUp подтягивает указатели перечисленных участников до last_message_id чата.
func (r *ChatMemberRepo) CatchUp(ctx context.Context, chatID int64, userIDs []int64) error {
	if len(userIDs) == 0 {
		return nil
	}
	_, err := chatExec(ctx, r.pool, "chat.members_catch_up", sq.Expr(
		`UPDATE chat_members cm
		SET last_read_message_id = c.last_message_id
		FROM chats c
		WHERE c.id = cm.chat_id AND cm.chat_id = $1 AND cm.user_id = ANY($2)
		  AND cm.last_read_message_id < c.last_message_id`,
		chatID, userIDs))
	return mapChatError("catch up members", err, nil)
}

// AdvanceRead сдвигает указатель прочтения участника только вперёд.
func (r *ChatMemberRepo) AdvanceRead(ctx context.Context, chatID, userID, messageID int64) (bool, error) {
	n, err := chatExec(ctx, r.pool, "chat.advance_read", sq.Expr(
		`UPDATE chat_members SET last_read_message_id = $3
		WHERE chat_id = $1 AND user_id = $2 AND last_read_message_id < $3
		  AND EXISTS (SELECT 1 FROM messages WHERE id = $3 AND chat_id = $1)`,
		chatID, userID, messageID))
	if err != nil {
		return false, mapChatError("advance read", err, nil)
	}
	if n == 1 {
		return true, nil
	}

	// Ничего не изменилось: различаем «не участник», «не то сообщение» и
	// «указатель уже не меньше».
	var isMember, messageOK bool
	err = chatQueryRow(ctx, r.pool, "chat.advance_read_check", sq.Expr(
		`SELECT EXISTS (SELECT 1 FROM chat_members WHERE chat_id = $1 AND user_id = $2),
		        EXISTS (SELECT 1 FROM messages WHERE id = $3 AND chat_id = $1)`,
		chatID, userID, messageID),
	).Scan(&isMember, &messageOK)
	switch {
	case err != nil:
		return false, mapChatError("advance read check", err, nil)
	case !isMember:
		return false, chat.ErrNotMember
	case !messageOK:
		return false, chat.ErrMessageNotFound
	default:
		return false, nil
	}
}

// ReadState возвращает мой указатель и максимум указателей остальных.
func (r *ChatMemberRepo) ReadState(ctx context.Context, chatID, userID int64) (mine, others int64, err error) {
	err = chatQueryRow(ctx, r.pool, "chat.read_state", sq.Expr(
		`SELECT cm.last_read_message_id,
		        COALESCE((SELECT max(o.last_read_message_id) FROM chat_members o
		                  WHERE o.chat_id = $1 AND o.user_id <> $2), 0)
		FROM chat_members cm
		WHERE cm.chat_id = $1 AND cm.user_id = $2`,
		chatID, userID),
	).Scan(&mine, &others)
	if err != nil {
		return 0, 0, mapChatError("read state", err, chat.ErrNotMember)
	}
	return mine, others, nil
}
