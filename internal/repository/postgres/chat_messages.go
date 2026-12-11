package postgres

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	sq "github.com/Masterminds/squirrel"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

// ChatMessageRepo — сообщения (chat.MessageStore).
//
// Вставка сериализуется по чату: в одной транзакции блокировка строки чата
// (SELECT … FOR UPDATE), INSERT, затем last_message_id = GREATEST(…). Поэтому
// сообщение с меньшим id чата никогда не становится видимым позже сообщения с
// большим — на этом стоят курсор after и указатель прочтения.
type ChatMessageRepo struct {
	pool *Pool
}

// NewChatMessageRepo создаёт репозиторий сообщений.
func NewChatMessageRepo(pool *Pool) *ChatMessageRepo {
	return &ChatMessageRepo{pool: pool}
}

// InsertText вставляет текстовое сообщение, идемпотентно по (автор, client_id).
func (r *ChatMessageRepo) InsertText(ctx context.Context, in chat.NewText) (chat.Message, bool, error) {
	var (
		msg     chat.Message
		created bool
	)
	err := r.pool.InTx(ctx, func(ctx context.Context) error {
		// Транзакция может повториться: результаты прошлой попытки не в счёт.
		msg, created = chat.Message{}, false
		if _, err := chatGet(ctx, r.pool, in.ChatID, true); err != nil {
			return err
		}

		// Повтор отправки: то же сообщение в этом чате или конфликт с другим.
		if !in.ClientID.IsZero() {
			existing, found, err := r.byClientID(ctx, in)
			if err != nil || found {
				msg = existing
				return err
			}
		}

		var quote *chat.Quote
		if in.ReplyToID != 0 {
			q, err := r.replyTarget(ctx, in.ChatID, in.ReplyToID)
			if err != nil {
				return err
			}
			quote = &q
		}

		var replyTo *int64
		if in.ReplyToID != 0 {
			replyTo = &in.ReplyToID
		}
		var row chatMessageRow
		err := chatQueryRow(ctx, r.pool, "chat.message_insert_text", infrapg.Builder().
			Insert("messages AS m").
			Columns(chatColChatID, "author_id", "kind", "text", "reply_to_id", "client_id").
			Values(in.ChatID, in.AuthorID, string(chat.KindText), in.Text, replyTo, chatClientIDParam(in.ClientID)).
			Suffix("ON CONFLICT (author_id, client_id) DO NOTHING RETURNING "+chatMessageBaseColumns),
		).Scan(row.dest(false)...)
		if infrapg.IsNoRows(err) {
			// Тот же client_id успела занять параллельная отправка (в другой
			// чат: в этот она ждала бы нашей блокировки). Перечитываем.
			existing, found, err := r.byClientID(ctx, in)
			if err == nil && !found {
				err = fmt.Errorf("insert text message: conflicting message disappeared")
			}
			msg = existing
			return err
		}
		if err != nil {
			return mapChatError("insert text message", err, nil)
		}
		m, _, err := row.message()
		if err != nil {
			return err
		}
		m.ReplyTo = quote
		if err := r.bumpLastMessage(ctx, in.ChatID, m.ID); err != nil {
			return err
		}
		msg, created = m, true
		return nil
	})
	if err != nil {
		return chat.Message{}, false, err
	}
	return msg, created, nil
}

// byClientID ищет сообщение автора с тем же client_id: в этом чате —
// возвращает его целиком (found), в другом — ErrIdempotencyConflict.
func (r *ChatMessageRepo) byClientID(ctx context.Context, in chat.NewText) (chat.Message, bool, error) {
	var id, chatID int64
	err := chatQueryRow(ctx, r.pool, "chat.message_by_client_id", infrapg.Builder().
		Select("id", chatColChatID).From("messages").
		Where(sq.Eq{"author_id": in.AuthorID, "client_id": chatClientIDParam(in.ClientID)}),
	).Scan(&id, &chatID)
	if infrapg.IsNoRows(err) {
		return chat.Message{}, false, nil
	}
	if err != nil {
		return chat.Message{}, false, mapChatError("find message by client_id", err, nil)
	}
	if chatID != in.ChatID {
		return chat.Message{}, false, chat.ErrIdempotencyConflict
	}
	m, err := r.Get(ctx, id)
	if err != nil {
		return chat.Message{}, false, err
	}
	return m, true, nil
}

// replyTarget возвращает цитату исходного сообщения: текстового и из этого
// же чата, иначе ErrReplyNotFound.
func (r *ChatMessageRepo) replyTarget(ctx context.Context, chatID, messageID int64) (chat.Quote, error) {
	q := chat.Quote{MessageID: messageID}
	err := chatQueryRow(ctx, r.pool, "chat.message_reply_target", infrapg.Builder().
		Select("author_id", "text").From("messages").
		Where(sq.Eq{"id": messageID, chatColChatID: chatID, "kind": string(chat.KindText)}),
	).Scan(&q.AuthorID, &q.Text)
	if err != nil {
		return chat.Quote{}, mapChatError("find reply target", err, chat.ErrReplyNotFound)
	}
	return q, nil
}

// bumpLastMessage продвигает last_message_id чата (под блокировкой строки чата).
func (r *ChatMessageRepo) bumpLastMessage(ctx context.Context, chatID, messageID int64) error {
	_, err := chatExec(ctx, r.pool, "chat.bump_last_message", infrapg.Builder().
		Update("chats").
		Set("last_message_id", sq.Expr("GREATEST(COALESCE(last_message_id, 0), ?)", messageID)).
		Where(sq.Eq{"id": chatID}))
	return mapChatError("update last message", err, nil)
}

// InsertSystem вставляет системное сообщение тем же путём, что и текстовое.
func (r *ChatMessageRepo) InsertSystem(ctx context.Context, chatID, actorID int64, ev chat.SystemEvent) (chat.Message, error) {
	payload, err := chatEncodeSystem(ev)
	if err != nil {
		return chat.Message{}, err
	}
	var msg chat.Message
	err = r.pool.InTx(ctx, func(ctx context.Context) error {
		msg = chat.Message{}
		if _, err := chatGet(ctx, r.pool, chatID, true); err != nil {
			return err
		}
		var row chatMessageRow
		err := chatQueryRow(ctx, r.pool, "chat.message_insert_system", infrapg.Builder().
			Insert("messages AS m").
			Columns(chatColChatID, "author_id", "kind", "system_event", "system_payload").
			Values(chatID, actorID, string(chat.KindSystem), string(ev.Type), payload).
			Suffix("RETURNING "+chatMessageBaseColumns),
		).Scan(row.dest(false)...)
		if err != nil {
			return mapChatError("insert system message", err, nil)
		}
		m, _, err := row.message()
		if err != nil {
			return err
		}
		if err := r.bumpLastMessage(ctx, chatID, m.ID); err != nil {
			return err
		}
		msg = m
		return nil
	})
	if err != nil {
		return chat.Message{}, err
	}
	return msg, nil
}

// Get возвращает сообщение с цитатой и реакциями.
func (r *ChatMessageRepo) Get(ctx context.Context, messageID int64) (chat.Message, error) {
	var row chatMessageRow
	err := chatQueryRow(ctx, r.pool, "chat.message_get", infrapg.Builder().
		Select(chatMessageColumns).
		From("messages m").
		LeftJoin(chatQuoteJoin).
		Where(sq.Eq{"m.id": messageID}),
	).Scan(row.dest(true)...)
	if err != nil {
		return chat.Message{}, mapChatError("get message", err, chat.ErrMessageNotFound)
	}
	m, _, err := row.message()
	if err != nil {
		return chat.Message{}, err
	}
	msgs := []chat.Message{m}
	if err := chatAttachReactions(ctx, r.pool, msgs); err != nil {
		return chat.Message{}, err
	}
	return msgs[0], nil
}

// GetForUpdate блокирует строку сообщения до конца транзакции и возвращает
// сообщение с цитатой и реакциями. FOR NO KEY UPDATE, а не FOR UPDATE:
// изменения реакций сообщения сериализуются (режим конфликтует сам с собой),
// но не ждут вставки, ссылающиеся на сообщение внешним ключом (ответы,
// реакции других сообщений берут FOR KEY SHARE).
func (r *ChatMessageRepo) GetForUpdate(ctx context.Context, messageID int64) (chat.Message, error) {
	var id int64
	err := chatQueryRow(ctx, r.pool, "chat.message_lock", infrapg.Builder().
		Select("id").From("messages").
		Where(sq.Eq{"id": messageID}).
		Suffix("FOR NO KEY UPDATE"),
	).Scan(&id)
	if err != nil {
		return chat.Message{}, mapChatError("lock message", err, chat.ErrMessageNotFound)
	}
	return r.Get(ctx, messageID)
}

// chatHistoryMode — вид запроса истории.
type chatHistoryMode int

const (
	chatHistoryLatest chatHistoryMode = iota
	chatHistoryBefore
	chatHistoryAfter
	chatHistoryAround
)

// chatHistoryPlan — нормализованный запрос истории.
type chatHistoryPlan struct {
	mode   chatHistoryMode
	cursor int64
	limit  int
	// aroundBefore — сколько сообщений окна around берётся с id ≤ cursor.
	aroundBefore int
}

// chatPlanHistory проверяет курсоры и нормализует limit.
func chatPlanHistory(q chat.HistoryQuery) (chatHistoryPlan, error) {
	p := chatHistoryPlan{limit: q.Limit}
	switch {
	case p.limit < 1:
		p.limit = chat.HistoryDefaultLimit
	case p.limit > chat.HistoryMaxLimit:
		p.limit = chat.HistoryMaxLimit
	}
	cursors := 0
	if q.Before != nil {
		cursors++
		p.mode, p.cursor = chatHistoryBefore, *q.Before
	}
	if q.After != nil {
		cursors++
		p.mode, p.cursor = chatHistoryAfter, *q.After
	}
	if q.Around != nil {
		cursors++
		p.mode, p.cursor = chatHistoryAround, *q.Around
	}
	if cursors > 1 {
		return chatHistoryPlan{}, fmt.Errorf("history: more than one cursor: %w", field.ErrInvalid)
	}
	p.aroundBefore = (p.limit + 1) / 2
	return p, nil
}

// chatAroundSQL — окно вокруг курсора: ⌈limit/2⌉ (+1 для признака
// has_more_before) с id ≤ $2 и остаток с id > $2, оба по индексу
// messages_chat_id_id_idx.
const chatAroundSQL = `(SELECT ` + chatMessageColumns + `
	FROM messages m LEFT JOIN ` + chatQuoteJoin + `
	WHERE m.chat_id = $1 AND m.id <= $2
	ORDER BY m.id DESC
	LIMIT $3)
UNION ALL
(SELECT ` + chatMessageColumns + `
	FROM messages m LEFT JOIN ` + chatQuoteJoin + `
	WHERE m.chat_id = $1 AND m.id > $2
	ORDER BY m.id
	LIMIT $4)`

// chatHistorySQL — запрос страницы истории. Назад (последние, before) и
// окно around берут на одну строку больше — признак has_more_before.
func chatHistorySQL(chatID int64, p chatHistoryPlan) (string, []any, error) {
	if p.mode == chatHistoryAround {
		return chatAroundSQL, []any{chatID, p.cursor, p.aroundBefore + 1, p.limit - p.aroundBefore}, nil
	}
	q := infrapg.Builder().
		Select(chatMessageColumns).
		From("messages m").
		LeftJoin(chatQuoteJoin).
		Where(sq.Eq{"m.chat_id": chatID})
	switch p.mode {
	case chatHistoryBefore:
		q = q.Where(sq.Lt{"m.id": p.cursor}).OrderBy("m.id DESC").Suffix("LIMIT ?", p.limit+1)
	case chatHistoryAfter:
		q = q.Where(sq.Gt{"m.id": p.cursor}).OrderBy("m.id").Suffix("LIMIT ?", p.limit)
	default:
		q = q.OrderBy("m.id DESC").Suffix("LIMIT ?", p.limit+1)
	}
	return q.ToSql()
}

// chatHistoryTestHook вызывается в History перед первым запросом; задаётся
// только тестами (chat_export_test.go), чтобы детерминированно вставить
// сообщения между запросами истории. В рабочем коде всегда nil.
var chatHistoryTestHook func()

// chatHasBeforeSQL — ближайшее сообщение не новее курсора (признак
// has_more_before для режима after). Не EXISTS: для большого чата планировщик
// выбирал под EXISTS последовательное сканирование до первого совпадения, а
// упорядоченный LIMIT 1 спускается по messages_chat_id_id_idx сразу к ответу.
const chatHasBeforeSQL = "SELECT id FROM messages WHERE chat_id = $1 AND id <= $2 ORDER BY id DESC LIMIT 1"

// History возвращает страницу истории чата: страница, last_message_id чата,
// для режима after — признак более ранних сообщений, реакции пачкой.
func (r *ChatMessageRepo) History(ctx context.Context, chatID int64, q chat.HistoryQuery) (chat.HistoryPage, error) {
	p, err := chatPlanHistory(q)
	if err != nil {
		return chat.HistoryPage{}, err
	}

	if chatHistoryTestHook != nil {
		chatHistoryTestHook()
	}

	sql, args, err := chatHistorySQL(chatID, p)
	if err != nil {
		return chat.HistoryPage{}, fmt.Errorf("build history query: %w", err)
	}
	rows, err := r.pool.Query(infrapg.WithQueryName(ctx, "chat.history"), sql, args...)
	if err != nil {
		return chat.HistoryPage{}, fmt.Errorf("query history: %w", err)
	}
	items, err := chatScanMessages(rows)
	if err != nil {
		return chat.HistoryPage{}, fmt.Errorf("scan history: %w", err)
	}
	slices.SortFunc(items, func(a, b chat.Message) int { return cmp.Compare(a.ID, b.ID) })

	// last_message_id — максимум id сообщений чата; поддерживается под
	// блокировкой чата, поэтому has_more_after сравнивается с ним, без EXISTS.
	// Читается ПОСЛЕ страницы: он только растёт, значит не меньше id любого
	// элемента страницы, и сообщение, зафиксированное между запросами, не
	// потеряется (has_more_after будет true). Прочитанный до страницы, он мог
	// бы оказаться меньше последнего элемента и дать ложный false.
	var lastMessageID *int64
	err = chatQueryRow(ctx, r.pool, "chat.history_last_message", infrapg.Builder().
		Select("last_message_id").From("chats").Where(sq.Eq{"id": chatID}),
	).Scan(&lastMessageID)
	if err != nil {
		return chat.HistoryPage{}, mapChatError("history last message", err, chat.ErrChatNotFound)
	}

	var page chat.HistoryPage
	// upper — наибольший id, покрытый страницей (для пустой — граница курсора).
	var upper int64
	switch p.mode {
	case chatHistoryLatest, chatHistoryBefore:
		if len(items) > p.limit {
			page.HasMoreBefore = true
			items = items[1:]
		}
		// Пустая страница последних: чат был пуст, всё, что есть теперь, — позже.
		if p.mode == chatHistoryBefore {
			upper = p.cursor - 1
		}
	case chatHistoryAfter:
		page.HasMoreBefore, err = r.hasBefore(ctx, chatID, p.cursor)
		if err != nil {
			return chat.HistoryPage{}, err
		}
		upper = p.cursor
	case chatHistoryAround:
		older := 0
		for _, m := range items {
			if m.ID <= p.cursor {
				older++
			}
		}
		if older > p.aroundBefore {
			page.HasMoreBefore = true
			items = items[1:]
		}
		upper = p.cursor
	}
	if len(items) > 0 {
		upper = items[len(items)-1].ID
	}
	page.HasMoreAfter = chatDeref(lastMessageID) > upper

	if err := chatAttachReactions(ctx, r.pool, items); err != nil {
		return chat.HistoryPage{}, err
	}
	if items == nil {
		items = []chat.Message{}
	}
	page.Items = items
	return page, nil
}

// hasBefore сообщает, есть ли в чате сообщения с id ≤ cursor.
func (r *ChatMessageRepo) hasBefore(ctx context.Context, chatID, cursor int64) (bool, error) {
	var id int64
	err := chatQueryRow(ctx, r.pool, "chat.history_has_before", sq.Expr(chatHasBeforeSQL, chatID, cursor)).Scan(&id)
	if infrapg.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, mapChatError("history has before", err, nil)
	}
	return true, nil
}
