package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	infrapg "github.com/arrowwhi/infrastructure/connections/postgres"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// Общие для репозиториев переписки списки колонок, сканеры и сборка
// доменных значений из строк.

// Имена колонок, встречающиеся во многих запросах.
const (
	chatColChatID = "chat_id"
	chatColUserID = "user_id"
)

// chatColumns — колонки чата в порядке chatRow.dest.
const chatColumns = "id, type, title, owner_id, direct_user_lo, direct_user_hi, last_message_id, created_at"

// chatMessageColumns — колонки сообщения m и его цитаты q (LEFT JOIN) в
// порядке chatMessageRow.dest(true).
const chatMessageColumns = `m.id, m.chat_id, m.author_id, m.kind, m.text, m.reply_to_id,
	m.system_event, m.system_payload, m.client_id, m.created_at,
	q.id, q.author_id, q.text`

// chatMessageBaseColumns — колонки сообщения без цитаты, для RETURNING.
const chatMessageBaseColumns = `m.id, m.chat_id, m.author_id, m.kind, m.text, m.reply_to_id,
	m.system_event, m.system_payload, m.client_id, m.created_at`

// chatQuoteJoin — цитата: исходное сообщение того же чата (nil, если его нет).
const chatQuoteJoin = "messages q ON q.id = m.reply_to_id AND q.chat_id = m.chat_id"

// chatRow — строка chats; nullable-колонки — указатели.
type chatRow struct {
	id            int64
	typ           string
	title         *string
	ownerID       int64
	directLo      *int64
	directHi      *int64
	lastMessageID *int64
	createdAt     time.Time
}

func (r *chatRow) dest() []any {
	return []any{&r.id, &r.typ, &r.title, &r.ownerID, &r.directLo, &r.directHi, &r.lastMessageID, &r.createdAt}
}

func (r *chatRow) chat() chat.Chat {
	return chat.Chat{
		ID:            r.id,
		Type:          chat.Type(r.typ),
		Title:         chatDeref(r.title),
		OwnerID:       r.ownerID,
		DirectUserLo:  chatDeref(r.directLo),
		DirectUserHi:  chatDeref(r.directHi),
		LastMessageID: chatDeref(r.lastMessageID),
		CreatedAt:     r.createdAt,
	}
}

// chatMessageRow — строка сообщения с цитатой. Все колонки nullable: в списке
// чатов сообщение приходит LEFT JOIN-ом и может отсутствовать.
type chatMessageRow struct {
	id          *int64
	chatID      *int64
	authorID    *int64
	kind        *string
	text        *string
	replyToID   *int64
	systemEvent *string
	payload     []byte
	clientID    pgtype.UUID
	createdAt   *time.Time
	quoteID     *int64
	quoteAuthor *int64
	quoteText   *string
}

func (r *chatMessageRow) dest(withQuote bool) []any {
	d := []any{
		&r.id, &r.chatID, &r.authorID, &r.kind, &r.text, &r.replyToID,
		&r.systemEvent, &r.payload, &r.clientID, &r.createdAt,
	}
	if withQuote {
		d = append(d, &r.quoteID, &r.quoteAuthor, &r.quoteText)
	}
	return d
}

// message собирает сообщение; ok = false, если сообщения в строке нет.
// Реакции — пустой список: их добавляет вызывающий.
func (r *chatMessageRow) message() (m chat.Message, ok bool, err error) {
	if r.id == nil {
		return chat.Message{}, false, nil
	}
	m = chat.Message{
		ID:        *r.id,
		ChatID:    chatDeref(r.chatID),
		AuthorID:  chatDeref(r.authorID),
		Kind:      chat.MessageKind(chatDeref(r.kind)),
		Text:      chatDeref(r.text),
		ReplyToID: chatDeref(r.replyToID),
		Reactions: []chat.ReactionGroup{},
	}
	if r.createdAt != nil {
		m.CreatedAt = *r.createdAt
	}
	if r.clientID.Valid {
		m.ClientID = chat.ClientID(r.clientID.Bytes)
	}
	if r.quoteID != nil {
		m.ReplyTo = &chat.Quote{MessageID: *r.quoteID, AuthorID: chatDeref(r.quoteAuthor), Text: chatDeref(r.quoteText)}
	}
	if r.systemEvent != nil {
		ev, err := chatDecodeSystem(chat.SystemEventType(*r.systemEvent), r.payload)
		if err != nil {
			return chat.Message{}, false, err
		}
		m.System = &ev
	}
	return m, true, nil
}

// chatScanMessages читает строки сообщений с цитатами и закрывает rows.
func chatScanMessages(rows pgx.Rows) ([]chat.Message, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (chat.Message, error) {
		var r chatMessageRow
		if err := row.Scan(r.dest(true)...); err != nil {
			return chat.Message{}, err
		}
		m, _, err := r.message()
		return m, err
	})
}

// chatUserRow — профиль пользователя (без хеша пароля), nullable для LEFT JOIN.
type chatUserRow struct {
	id        *int64
	login     *string
	name      *string
	email     *string
	createdAt *time.Time
}

func (r *chatUserRow) dest() []any {
	return []any{&r.id, &r.login, &r.name, &r.email, &r.createdAt}
}

func (r *chatUserRow) user() *user.User {
	if r.id == nil {
		return nil
	}
	u := &user.User{ID: *r.id, Login: chatDeref(r.login), Name: chatDeref(r.name), Email: chatDeref(r.email)}
	if r.createdAt != nil {
		u.CreatedAt = *r.createdAt
	}
	return u
}

// chatSystemPayload — system_payload в jsonb; ключи — как в api/schemas/System*.yaml.
type chatSystemPayload struct {
	UserIDs     []int64 `json:"user_ids,omitempty"`
	UserID      int64   `json:"user_id,omitempty"`
	Title       string  `json:"title,omitempty"`
	DurationSec int     `json:"duration_sec"`
	Reason      string  `json:"reason,omitempty"`
}

// chatEncodeSystem кодирует поля события, относящиеся к его виду, в объект
// JSON; у событий без полей — {}.
func chatEncodeSystem(ev chat.SystemEvent) ([]byte, error) {
	var payload map[string]any
	switch ev.Type {
	case chat.EventMembersAdded:
		ids := ev.UserIDs
		if ids == nil {
			ids = []int64{}
		}
		payload = map[string]any{"user_ids": ids}
	case chat.EventMemberRemoved, chat.EventOwnerChanged:
		payload = map[string]any{"user_id": ev.UserID}
	case chat.EventGroupRenamed:
		payload = map[string]any{"title": ev.Title}
	case chat.EventCallEnded:
		payload = map[string]any{"duration_sec": ev.DurationSec}
	case chat.EventCallMissed:
		payload = map[string]any{"reason": string(ev.MissedReason)}
	default:
		payload = map[string]any{}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode system payload: %w", err)
	}
	return b, nil
}

// chatDecodeSystem — обратное chatEncodeSystem; NULL читается как событие без полей.
func chatDecodeSystem(typ chat.SystemEventType, payload []byte) (chat.SystemEvent, error) {
	ev := chat.SystemEvent{Type: typ}
	if len(payload) == 0 {
		return ev, nil
	}
	var p chatSystemPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return chat.SystemEvent{}, fmt.Errorf("decode system payload: %w", err)
	}
	switch typ {
	case chat.EventMembersAdded:
		ev.UserIDs = p.UserIDs
	case chat.EventMemberRemoved, chat.EventOwnerChanged:
		ev.UserID = p.UserID
	case chat.EventGroupRenamed:
		ev.Title = p.Title
	case chat.EventCallEnded:
		ev.DurationSec = p.DurationSec
	case chat.EventCallMissed:
		ev.MissedReason = chat.MissedReason(p.Reason)
	}
	return ev, nil
}

// chatClientIDParam — client_id для запроса: нулевой пишется как NULL.
func chatClientIDParam(id chat.ClientID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: !id.IsZero()}
}

// chatReactionsSQL — реакции пачки сообщений одним запросом.
func chatReactionsSQL(messageIDs []int64) (string, []any, error) {
	return infrapg.Builder().
		Select("message_id", chatColUserID, "emoji", "created_at").
		From("reactions").
		Where("message_id = ANY(?)", messageIDs).
		OrderBy("message_id", "created_at", chatColUserID).
		ToSql()
}

// chatLoadReactions возвращает реакции сообщений, сгруппированные по видам.
// Один запрос на любую пачку.
func chatLoadReactions(ctx context.Context, pool *Pool, messageIDs []int64) (map[int64][]chat.ReactionGroup, error) {
	out := make(map[int64][]chat.ReactionGroup, len(messageIDs))
	if len(messageIDs) == 0 {
		return out, nil
	}
	sql, args, err := chatReactionsSQL(messageIDs)
	if err != nil {
		return nil, fmt.Errorf("build reactions query: %w", err)
	}
	rows, err := pool.Query(infrapg.WithQueryName(ctx, "chat.reactions_by_messages"), sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query reactions: %w", err)
	}
	reactions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (chat.Reaction, error) {
		var (
			r     chat.Reaction
			emoji string
		)
		err := row.Scan(&r.MessageID, &r.UserID, &emoji, &r.CreatedAt)
		r.Emoji = chat.Emoji(emoji)
		return r, err
	})
	if err != nil {
		return nil, fmt.Errorf("scan reactions: %w", err)
	}
	byMessage := make(map[int64][]chat.Reaction, len(messageIDs))
	for _, r := range reactions {
		byMessage[r.MessageID] = append(byMessage[r.MessageID], r)
	}
	for id, rs := range byMessage {
		out[id] = chat.GroupReactions(rs)
	}
	return out, nil
}

// chatAttachReactions раскладывает реакции по сообщениям среза.
func chatAttachReactions(ctx context.Context, pool *Pool, msgs []chat.Message) error {
	ids := make([]int64, 0, len(msgs))
	for i := range msgs {
		ids = append(ids, msgs[i].ID)
	}
	byMessage, err := chatLoadReactions(ctx, pool, ids)
	if err != nil {
		return err
	}
	for i := range msgs {
		if groups, ok := byMessage[msgs[i].ID]; ok {
			msgs[i].Reactions = groups
		}
	}
	return nil
}

// chatQueryRow выполняет собранный squirrel запрос с именем name.
func chatQueryRow(ctx context.Context, pool *Pool, name string, b sq.Sqlizer) pgx.Row {
	sql, args, err := b.ToSql()
	if err != nil {
		return chatErrRow{err: fmt.Errorf("build query %s: %w", name, err)}
	}
	return pool.QueryRow(infrapg.WithQueryName(ctx, name), sql, args...)
}

// chatExec выполняет собранный squirrel запрос без возврата строк и
// возвращает число затронутых строк.
func chatExec(ctx context.Context, pool *Pool, name string, b sq.Sqlizer) (int64, error) {
	sql, args, err := b.ToSql()
	if err != nil {
		return 0, fmt.Errorf("build query %s: %w", name, err)
	}
	tag, err := pool.Exec(infrapg.WithQueryName(ctx, name), sql, args...)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// chatErrRow — pgx.Row с заранее известной ошибкой (не собрался запрос).
type chatErrRow struct{ err error }

func (r chatErrRow) Scan(...any) error { return r.err }

func chatDeref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
