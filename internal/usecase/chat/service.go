package chat

import (
	"context"
	"errors"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
)

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -destination=mocks/ports.go -package=mocks github.com/arrowwhi/messenger-stream/internal/domain/chat ChatStore,MemberStore,MessageStore,ReactionStore,Transactor
//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -destination=mocks/realtime.go -package=mocks github.com/arrowwhi/messenger-stream/internal/domain/realtime Publisher

// Deps — зависимости сервиса. Calls можно не задавать: тогда выводить из
// звонка некого (тесты, сборка без звонков). Presence тоже необязателен (без него
// снимки присутствия при изменении круга видимости не рассылаются).
type Deps struct {
	Chats     chat.ChatStore
	Members   chat.MemberStore
	Messages  chat.MessageStore
	Reactions chat.ReactionStore
	Tx        chat.Transactor
	// Events — рассылка событий клиентам (хаб WebSocket).
	Events realtime.Publisher
	// Calls — вывод удалённого участника из звонка группы.
	Calls CallRoster
	// Presence — свежие снимки присутствия при изменении круга видимости.
	Presence PresenceNotifier
}

// Service — сценарии переписки.
type Service struct {
	chats     chat.ChatStore
	members   chat.MemberStore
	messages  chat.MessageStore
	reactions chat.ReactionStore
	tx        chat.Transactor
	events    realtime.Publisher
	calls     CallRoster
	presence  PresenceNotifier
}

// NewService собирает сервис.
func NewService(d Deps) (*Service, error) {
	if d.Chats == nil || d.Members == nil || d.Messages == nil || d.Reactions == nil || d.Tx == nil || d.Events == nil {
		return nil, errors.New("chat: stores, transactor and publisher are required")
	}
	s := &Service{
		chats:     d.Chats,
		members:   d.Members,
		messages:  d.Messages,
		reactions: d.Reactions,
		tx:        d.Tx,
		events:    d.Events,
		calls:     d.Calls,
		presence:  d.Presence,
	}
	if s.calls == nil {
		s.calls = noCalls{}
	}
	if s.presence == nil {
		s.presence = noPresence{}
	}
	return s, nil
}

// inTx выполняет fn в транзакции с очередью событий. Очередь обнуляется в
// начале каждой попытки (fn может быть вызвана повторно) и рассылается только
// после успешной фиксации — на контексте без отмены (detached). Всё, что нужно
// для ответа вызывающему, fn читает внутри транзакции: после фиксации ошибка
// чтения превратила бы выполненное изменение в 500.
func (s *Service) inTx(ctx context.Context, fn func(ctx context.Context, out *outbox) error) error {
	var out outbox
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		out = outbox{}
		return fn(ctx, &out)
	})
	if err != nil {
		return err
	}
	pubCtx, cancel := detached(ctx)
	defer cancel()
	s.flush(pubCtx, &out)
	return nil
}

// publishTimeout ограничивает рассылку после фиксации (чтение вида чата для
// каждого получателя).
const publishTimeout = 5 * time.Second

// detached — контекст для работы после фиксации: изменение уже сделано, и
// обрыв запроса клиентом не должен терять события для остальных. Значения
// (логгер, request_id) сохраняются, отмена — нет; срок — publishTimeout.
func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
}

// memberOf проверяет участие пользователя: не участник — ErrChatNotFound
// (чужой чат неотличим от несуществующего).
func (s *Service) memberOf(ctx context.Context, chatID, userID int64) (chat.Member, error) {
	m, err := s.members.Get(ctx, chatID, userID)
	if errors.Is(err, chat.ErrNotMember) {
		return chat.Member{}, chat.ErrChatNotFound
	}
	return m, err
}

// lockGroupAsMember блокирует строку чата, проверяет участие actorID и что
// это группа. ownerOnly — действие только для владельца (иначе ErrForbidden).
func (s *Service) lockGroupAsMember(ctx context.Context, chatID, actorID int64, ownerOnly bool) (chat.Chat, error) {
	c, err := s.chats.GetForUpdate(ctx, chatID)
	if err != nil {
		return chat.Chat{}, err
	}
	if _, err := s.memberOf(ctx, chatID, actorID); err != nil {
		return chat.Chat{}, err
	}
	if !c.IsGroup() {
		return chat.Chat{}, chat.ErrGroupOnly
	}
	if ownerOnly && !c.IsOwner(actorID) {
		return chat.Chat{}, ErrForbidden
	}
	return c, nil
}

// contains сообщает, что id есть в списке.
func contains(ids []int64, id int64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// without возвращает ids без перечисленных в drop (порядок сохраняется).
func without(ids, drop []int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if !contains(drop, id) {
			out = append(out, id)
		}
	}
	return out
}

// uniqueIDs убирает повторы и skip, сохраняя порядок первого появления.
func uniqueIDs(ids []int64, skip int64) []int64 {
	out := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id == skip {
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
