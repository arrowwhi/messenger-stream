package chat

import (
	"context"
	"time"
)

// Порты хранилища переписки. Объявлены здесь, у потребителя (usecase chat),
// реализует их repository/postgres.
//
// Хранилище держит инварианты хранения (пара личного чата, владелец — участник,
// указатель прочтения только растёт, порядок id сообщений в чате = порядок
// фиксации). Кто действует — участник ли автор, владелец ли актёр, не системное
// ли сообщение под реакцией — проверяет сервисный слой.
//
// Правило порядка блокировок: сначала строка чата, потом остальное.

// Transactor выполняет несколько операций хранилищ атомарно: методы портов,
// вызванные с контекстом из fn, идут в одну транзакцию.
type Transactor interface {
	// WithinTx выполняет fn в транзакции; ошибка fn откатывает её. Вложенный
	// вызов — точка сохранения. fn может быть вызвана повторно (deadlock,
	// serialization failure), поэтому внутри — только работа с хранилищами,
	// без внешних побочных эффектов (рассылка событий, счётчики в памяти).
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// ListCursor — позиция в списке чатов (порядок: чаты без сообщений сверху по
// убыванию CreatedAt и ID, далее по убыванию LastMessageID).
//
// LastMessageID == 0 — курсор стоит на чате без сообщений. CreatedAt хранится
// в базе с точностью до микросекунды: курсор должен переносить значение,
// прочитанное из хранилища, без округления.
type ListCursor struct {
	LastMessageID int64
	CreatedAt     time.Time
	ChatID        int64
}

// ChatStore — чаты.
type ChatStore interface {
	// OpenDirect возвращает личный чат пары или создаёт его вместе с обоими
	// участниками (created = true). Идемпотентно и безопасно при гонке, в том
	// числе встречной (A→B и B→A). Сам с собой — ErrSelfChat; собеседника
	// нет — ErrUserNotFound.
	OpenDirect(ctx context.Context, creatorID, peerID int64) (c Chat, created bool, err error)
	// CreateGroup создаёт группу и участников (владелец и memberIDs без
	// повторов и без самого владельца) одной транзакцией. Указатели прочтения —
	// 0; системные сообщения и CatchUp вызывает сервисный слой. Кого-то из
	// пользователей нет — ErrUserNotFound.
	CreateGroup(ctx context.Context, ownerID int64, title string, memberIDs []int64) (Chat, error)
	// Get возвращает чат; нет — ErrChatNotFound.
	Get(ctx context.Context, chatID int64) (Chat, error)
	// GetForUpdate — Get с блокировкой строки чата (SELECT … FOR UPDATE) до
	// конца транзакции; имеет смысл только внутри Transactor.WithinTx.
	GetForUpdate(ctx context.Context, chatID int64) (Chat, error)
	// GetView возвращает чат глазами участника (без условия видимости пустого
	// личного чата); чата нет или пользователь не участник — ErrChatNotFound.
	GetView(ctx context.Context, chatID, userID int64) (View, error)
	// ListViews возвращает страницу чатов пользователя (limit ≥ 1, иначе
	// field.ErrInvalid) после курсора after (nil — с начала). Пустой личный чат
	// виден только создавшему. next — курсор следующей страницы, nil — дальше
	// пусто. Постоянное число запросов на страницу.
	ListViews(ctx context.Context, userID int64, after *ListCursor, limit int) (items []View, next *ListCursor, err error)
	// Rename меняет название группы; у личного чата — ErrGroupOnly, нет
	// чата — ErrChatNotFound.
	Rename(ctx context.Context, chatID int64, title string) error
}

// MemberStore — участники чатов и указатели прочтения.
//
// Указатель нового участника (допущение контракта): история видна целиком, но
// не считается непрочитанной — Add ставит указатель на текущий
// last_message_id чата, CatchUp подтягивает его после системного сообщения.
type MemberStore interface {
	// List — участники с профилями: владелец группы первым, далее по имени,
	// затем по id. IsOwner — только у владельца группы (у личного чата
	// владельца нет). Нет чата — ErrChatNotFound.
	List(ctx context.Context, chatID int64) ([]MemberProfile, error)
	// IDs — id участников по возрастанию. Нет чата — ErrChatNotFound.
	IDs(ctx context.Context, chatID int64) ([]int64, error)
	// Get — участие пользователя; не участник — ErrNotMember.
	Get(ctx context.Context, chatID, userID int64) (Member, error)
	// Add добавляет участников в группу (личный чат — ErrGroupOnly, нет чата —
	// ErrChatNotFound). Уже состоящие и повторы игнорируются; кого-то нет —
	// ErrUserNotFound, никто не добавлен. added — добавленные в порядке
	// userIDs. Указатель новичка — текущий last_message_id чата (или 0).
	Add(ctx context.Context, chatID int64, userIDs []int64) (added []int64, err error)
	// Remove удаляет участника группы — и «удалить», и «выйти». Владелец,
	// оставшийся единственным участником, удаляет группу целиком вместе с
	// перепиской (groupDeleted = true); владелец при других участниках —
	// ErrOwnerMustTransfer. Не участник — ErrNotMember, личный чат —
	// ErrGroupOnly, нет чата — ErrChatNotFound.
	Remove(ctx context.Context, chatID, userID int64) (groupDeleted bool, err error)
	// TransferOwnership делает участника владельцем группы; прежний владелец
	// остаётся участником. Не участник — ErrNotMember, личный чат —
	// ErrGroupOnly, нет чата — ErrChatNotFound.
	TransferOwnership(ctx context.Context, chatID, newOwnerID int64) error
	// CatchUp подтягивает указатели перечисленных участников до
	// last_message_id чата (только вперёд). Не участники пропускаются.
	CatchUp(ctx context.Context, chatID int64, userIDs []int64) error
	// AdvanceRead сдвигает указатель участника до messageID, только вперёд:
	// меньшее или равное значение — changed = false без ошибки. Не участник —
	// ErrNotMember, сообщение не из этого чата — ErrMessageNotFound.
	AdvanceRead(ctx context.Context, chatID, userID, messageID int64) (changed bool, err error)
	// ReadState — мой указатель и максимум указателей остальных участников
	// (0, если их нет). Не участник — ErrNotMember.
	ReadState(ctx context.Context, chatID, userID int64) (mine, others int64, err error)
}

// NewText — текстовое сообщение к отправке. ReplyToID == 0 — не ответ;
// нулевой ClientID — без идемпотентности.
type NewText struct {
	ChatID    int64
	AuthorID  int64
	Text      string
	ReplyToID int64
	ClientID  ClientID
}

// HistoryQuery — страница истории. Задаётся не больше одного курсора
// (иначе field.ErrInvalid); все nil — последние Limit сообщений.
//
//	Before=N — сообщения с id < N;
//	After=N  — с id > N;
//	Around=N — ⌈Limit/2⌉ сообщений с id ≤ N и остаток с id > N, без добора
//	           с другой стороны, если с одной сообщений меньше.
//
// Limit нормализуется: меньше 1 — HistoryDefaultLimit, больше
// HistoryMaxLimit — HistoryMaxLimit.
type HistoryQuery struct {
	Before *int64
	After  *int64
	Around *int64
	Limit  int
}

// HistoryPage — страница истории: Items по возрастанию id; HasMoreBefore и
// HasMoreAfter — есть ли сообщения раньше первого и позже последнего (для
// пустой страницы — раньше и позже границы курсора).
type HistoryPage struct {
	Items         []Message
	HasMoreBefore bool
	HasMoreAfter  bool
}

// MessageStore — сообщения. Вставка сериализуется по чату (блокировка строки
// чата FOR UPDATE, вставка, last_message_id = GREATEST(…)), поэтому id
// сообщений чата растут в порядке фиксации.
type MessageStore interface {
	// InsertText вставляет текстовое сообщение; идемпотентно по (автор,
	// ClientID): повтор в том же чате возвращает уже созданное (с цитатой и
	// реакциями) и created = false, в другом чате — ErrIdempotencyConflict.
	// ReplyToID — текстовое сообщение этого же чата, иначе ErrReplyNotFound.
	// Нет чата — ErrChatNotFound.
	InsertText(ctx context.Context, m NewText) (msg Message, created bool, err error)
	// InsertSystem вставляет системное сообщение от имени actorID. Нет чата —
	// ErrChatNotFound.
	InsertSystem(ctx context.Context, chatID, actorID int64, ev SystemEvent) (Message, error)
	// Get — сообщение с цитатой и реакциями; нет — ErrMessageNotFound.
	Get(ctx context.Context, messageID int64) (Message, error)
	// GetForUpdate — Get с блокировкой строки сообщения до конца транзакции
	// (SELECT … FOR NO KEY UPDATE): изменения реакций одного сообщения идут по
	// очереди, и снимок реакций после изменения не теряет параллельные.
	// Имеет смысл только внутри Transactor.WithinTx.
	GetForUpdate(ctx context.Context, messageID int64) (Message, error)
	// History — страница истории чата с цитатами и реакциями (постоянное
	// число запросов). Нет чата — ErrChatNotFound.
	History(ctx context.Context, chatID int64, q HistoryQuery) (HistoryPage, error)
}

// ReactionStore — реакции. Что сообщение не системное и пользователь —
// участник чата, проверяет сервисный слой.
type ReactionStore interface {
	// Set ставит реакцию пользователя (одна на пользователя: новая заменяет
	// прежнюю и встаёт в конец порядка). changed = false — та же реакция уже
	// стояла. Нет сообщения — ErrMessageNotFound.
	Set(ctx context.Context, messageID, userID int64, e Emoji) (changed bool, err error)
	// Remove снимает реакцию пользователя; идемпотентно (changed = false —
	// реакции не было).
	Remove(ctx context.Context, messageID, userID int64) (changed bool, err error)
	// ListByMessage — реакции сообщения по видам, в порядке первой постановки.
	ListByMessage(ctx context.Context, messageID int64) ([]ReactionGroup, error)
}
