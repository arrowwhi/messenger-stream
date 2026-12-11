package postgres

import (
	"context"
	"fmt"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

// Compile-time проверки: репозитории и Transactor удовлетворяют портам chat.
var (
	_ chat.Transactor    = (*Transactor)(nil)
	_ chat.ChatStore     = (*ChatRepo)(nil)
	_ chat.MemberStore   = (*ChatMemberRepo)(nil)
	_ chat.MessageStore  = (*ChatMessageRepo)(nil)
	_ chat.ReactionStore = (*ChatReactionRepo)(nil)
)

// ChatRepo — чаты (chat.ChatStore).
type ChatRepo struct {
	pool *Pool
}

// NewChatRepo создаёт репозиторий чатов.
func NewChatRepo(pool *Pool) *ChatRepo {
	return &ChatRepo{pool: pool}
}

// OpenDirect возвращает личный чат пары или создаёт его с обоими участниками.
// Встречная гонка разрешается уникальностью (direct_user_lo, direct_user_hi):
// вторая вставка ждёт первую и ничего не вставляет, после чего чат читается.
func (r *ChatRepo) OpenDirect(ctx context.Context, creatorID, peerID int64) (chat.Chat, bool, error) {
	lo, hi, err := chat.DirectPair(creatorID, peerID)
	if err != nil {
		return chat.Chat{}, false, err
	}

	var (
		c       chat.Chat
		created bool
	)
	err = r.pool.InTx(ctx, func(ctx context.Context) error {
		// Транзакция может повториться: результаты прошлой попытки не в счёт.
		c, created = chat.Chat{}, false
		var row chatRow
		err := chatQueryRow(ctx, r.pool, "chat.open_direct_insert", infrapg.Builder().
			Insert("chats").
			Columns("type", "owner_id", "direct_user_lo", "direct_user_hi").
			Values(string(chat.TypeDirect), creatorID, lo, hi).
			Suffix("ON CONFLICT (direct_user_lo, direct_user_hi) DO NOTHING RETURNING "+chatColumns),
		).Scan(row.dest()...)
		switch {
		case err == nil:
			created = true
		case infrapg.IsNoRows(err):
			// Чат пары уже есть (или его только что создала встречная транзакция).
			err = chatQueryRow(ctx, r.pool, "chat.get_direct", infrapg.Builder().
				Select(chatColumns).From("chats").
				Where(sq.Eq{"direct_user_lo": lo, "direct_user_hi": hi}),
			).Scan(row.dest()...)
			if err != nil {
				return mapChatError("get direct chat", err, nil)
			}
			c = row.chat()
			return nil
		default:
			return mapChatError("insert direct chat", err, nil)
		}
		c = row.chat()

		_, err = chatExec(ctx, r.pool, "chat.open_direct_members", infrapg.Builder().
			Insert("chat_members").
			Columns(chatColChatID, chatColUserID).
			Values(c.ID, lo).
			Values(c.ID, hi))
		return mapChatError("insert direct members", err, nil)
	})
	if err != nil {
		return chat.Chat{}, false, err
	}
	return c, created, nil
}

// CreateGroup создаёт группу и её участников одной транзакцией.
func (r *ChatRepo) CreateGroup(ctx context.Context, ownerID int64, title string, memberIDs []int64) (chat.Chat, error) {
	ids := append([]int64{ownerID}, chatUniqueIDs(memberIDs, ownerID)...)

	var c chat.Chat
	err := r.pool.InTx(ctx, func(ctx context.Context) error {
		c = chat.Chat{}
		var row chatRow
		err := chatQueryRow(ctx, r.pool, "chat.create_group", infrapg.Builder().
			Insert("chats").
			Columns("type", "title", "owner_id").
			Values(string(chat.TypeGroup), title, ownerID).
			Suffix("RETURNING "+chatColumns),
		).Scan(row.dest()...)
		if err != nil {
			return mapChatError("insert group", err, nil)
		}
		c = row.chat()

		_, err = chatExec(ctx, r.pool, "chat.create_group_members", sq.Expr(
			`INSERT INTO chat_members (chat_id, user_id) SELECT $1, u FROM unnest($2::bigint[]) AS u`,
			c.ID, ids))
		return mapChatError("insert group members", err, nil)
	})
	if err != nil {
		return chat.Chat{}, err
	}
	return c, nil
}

// Get возвращает чат.
func (r *ChatRepo) Get(ctx context.Context, chatID int64) (chat.Chat, error) {
	return chatGet(ctx, r.pool, chatID, false)
}

// GetForUpdate возвращает чат, блокируя его строку до конца транзакции.
func (r *ChatRepo) GetForUpdate(ctx context.Context, chatID int64) (chat.Chat, error) {
	return chatGet(ctx, r.pool, chatID, true)
}

// chatGet читает чат, при forUpdate — с блокировкой строки (FOR UPDATE).
func chatGet(ctx context.Context, pool *Pool, chatID int64, forUpdate bool) (chat.Chat, error) {
	q := infrapg.Builder().Select(chatColumns).From("chats").Where(sq.Eq{"id": chatID})
	name := "chat.get"
	if forUpdate {
		q = q.Suffix("FOR UPDATE")
		name = "chat.get_for_update"
	}
	var row chatRow
	if err := chatQueryRow(ctx, pool, name, q).Scan(row.dest()...); err != nil {
		return chat.Chat{}, mapChatError("get chat", err, chat.ErrChatNotFound)
	}
	return row.chat(), nil
}

// Rename меняет название группы.
func (r *ChatRepo) Rename(ctx context.Context, chatID int64, title string) error {
	n, err := chatExec(ctx, r.pool, "chat.rename", infrapg.Builder().
		Update("chats").
		Set("title", title).
		Where(sq.Eq{"id": chatID, "type": string(chat.TypeGroup)}))
	if err != nil {
		return mapChatError("rename chat", err, nil)
	}
	if n == 1 {
		return nil
	}
	// Ничего не обновлено: чата нет или он личный.
	if _, err := r.Get(ctx, chatID); err != nil {
		return err
	}
	return chat.ErrGroupOnly
}

// Список чатов и чат глазами участника — один запрос на страницу: CTE page
// выбирает чаты пользователя по индексу chat_members_user_id_idx, остальное
// (собеседник, последнее сообщение с цитатой, число участников, максимум
// чужих указателей, непрочитанные) считается только для строк страницы.
// Реакции последних сообщений — отдельным пакетным запросом.
const (
	chatViewsPageHead = `WITH page AS MATERIALIZED (
  SELECT c.id, c.type, c.title, c.owner_id, c.direct_user_lo, c.direct_user_hi,
         c.last_message_id, c.created_at, cm.last_read_message_id AS my_last_read
  FROM chat_members cm
  JOIN chats c ON c.id = cm.chat_id
  WHERE cm.user_id = $1
`
	chatViewsPageTail = `  ORDER BY c.last_message_id DESC NULLS FIRST, c.created_at DESC, c.id DESC
  LIMIT $2
)
SELECT p.id, p.type, p.title, p.owner_id, p.direct_user_lo, p.direct_user_hi,
       p.last_message_id, p.created_at, p.my_last_read,
       mc.member_count, mc.others_last_read, u.unread_count,
       peer.id, peer.login, peer.name, peer.email, peer.created_at,
       lm.id, lm.chat_id, lm.author_id, lm.kind, lm.text, lm.reply_to_id,
       lm.system_event, lm.system_payload, lm.client_id, lm.created_at,
       q.id, q.author_id, q.text
FROM page p
LEFT JOIN users peer ON peer.id = CASE WHEN p.type = 'direct' THEN p.direct_user_lo + p.direct_user_hi - $1 END
LEFT JOIN messages lm ON lm.id = p.last_message_id
LEFT JOIN messages q ON q.id = lm.reply_to_id AND q.chat_id = lm.chat_id
CROSS JOIN LATERAL (
  SELECT count(*) AS member_count,
         COALESCE(max(m.last_read_message_id) FILTER (WHERE m.user_id <> $1), 0) AS others_last_read
  FROM chat_members m
  WHERE m.chat_id = p.id
) mc
CROSS JOIN LATERAL (
  SELECT count(*) AS unread_count
  FROM messages m
  WHERE m.chat_id = p.id AND m.id > p.my_last_read AND m.author_id <> $1
) u
ORDER BY p.last_message_id DESC NULLS FIRST, p.created_at DESC, p.id DESC`

	// Пустой личный чат виден только создавшему.
	chatViewsVisible = `    AND (c.type = 'group' OR c.last_message_id IS NOT NULL OR c.owner_id = $1)
`
	// Курсор на чате без сообщений: дальше пустые чаты старше курсора и все
	// чаты с сообщениями.
	chatViewsAfterEmpty = `    AND ((c.last_message_id IS NULL AND (c.created_at, c.id) < ($3, $4)) OR c.last_message_id IS NOT NULL)
`
	// Курсор на чате с сообщениями: дальше чаты с меньшим last_message_id
	// (он уникален — id сообщения).
	chatViewsAfterLast = `    AND c.last_message_id < $3
`
	// Один чат по id (GetView), без условия видимости.
	chatViewsOne = `    AND c.id = $3
`
)

// chatListViewsSQL — запрос страницы списка чатов: $1 — пользователь,
// $2 — limit+1 (лишняя строка — признак следующей страницы), далее курсор.
func chatListViewsSQL(userID int64, after *chat.ListCursor, limit int) (string, []any) {
	sql := chatViewsPageHead + chatViewsVisible
	args := []any{userID, limit + 1}
	switch {
	case after == nil:
	case after.LastMessageID == 0:
		sql += chatViewsAfterEmpty
		args = append(args, after.CreatedAt, after.ChatID)
	default:
		sql += chatViewsAfterLast
		args = append(args, after.LastMessageID)
	}
	return sql + chatViewsPageTail, args
}

// chatGetViewSQL — тот же запрос для одного чата.
func chatGetViewSQL(chatID, userID int64) (string, []any) {
	return chatViewsPageHead + chatViewsOne + chatViewsPageTail, []any{userID, 1, chatID}
}

// GetView возвращает чат глазами участника.
func (r *ChatRepo) GetView(ctx context.Context, chatID, userID int64) (chat.View, error) {
	sql, args := chatGetViewSQL(chatID, userID)
	views, err := r.queryViews(infrapg.WithQueryName(ctx, "chat.get_view"), sql, args)
	if err != nil {
		return chat.View{}, err
	}
	if len(views) == 0 {
		return chat.View{}, chat.ErrChatNotFound
	}
	return views[0], nil
}

// ListViews возвращает страницу чатов пользователя.
func (r *ChatRepo) ListViews(ctx context.Context, userID int64, after *chat.ListCursor, limit int) ([]chat.View, *chat.ListCursor, error) {
	if limit < 1 {
		return nil, nil, fmt.Errorf("list chats: limit %d: %w", limit, field.ErrInvalid)
	}
	sql, args := chatListViewsSQL(userID, after, limit)
	views, err := r.queryViews(infrapg.WithQueryName(ctx, "chat.list_views"), sql, args)
	if err != nil {
		return nil, nil, err
	}
	if len(views) <= limit {
		return views, nil, nil
	}
	views = views[:limit]
	last := views[limit-1].Chat
	return views, &chat.ListCursor{LastMessageID: last.LastMessageID, CreatedAt: last.CreatedAt, ChatID: last.ID}, nil
}

// queryViews выполняет запрос представлений и добавляет реакции последних
// сообщений одним запросом.
func (r *ChatRepo) queryViews(ctx context.Context, sql string, args []any) ([]chat.View, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query chat views: %w", err)
	}
	views, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (chat.View, error) {
		var (
			c                      chatRow
			myLastRead, othersLast int64
			memberCount, unreadCnt int
			peer                   chatUserRow
			msg                    chatMessageRow
		)
		dest := c.dest()
		dest = append(dest, &myLastRead, &memberCount, &othersLast, &unreadCnt)
		dest = append(dest, peer.dest()...)
		dest = append(dest, msg.dest(true)...)
		if err := row.Scan(dest...); err != nil {
			return chat.View{}, err
		}
		v := chat.View{
			Chat:                    c.chat(),
			MemberCount:             memberCount,
			UnreadCount:             unreadCnt,
			MyLastReadMessageID:     myLastRead,
			OthersLastReadMessageID: othersLast,
		}
		if v.Chat.Type == chat.TypeDirect {
			v.Peer = peer.user()
		}
		m, ok, err := msg.message()
		if err != nil {
			return chat.View{}, err
		}
		if ok {
			v.LastMessage = &m
		}
		return v, nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan chat views: %w", err)
	}

	ids := make([]int64, 0, len(views))
	for i := range views {
		if views[i].LastMessage != nil {
			ids = append(ids, views[i].LastMessage.ID)
		}
	}
	byMessage, err := chatLoadReactions(ctx, r.pool, ids)
	if err != nil {
		return nil, err
	}
	for i := range views {
		if lm := views[i].LastMessage; lm != nil {
			if groups, ok := byMessage[lm.ID]; ok {
				lm.Reactions = groups
			}
		}
	}
	return views, nil
}

// chatUniqueIDs убирает повторы и exclude, сохраняя порядок.
func chatUniqueIDs(ids []int64, exclude int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id == exclude {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
