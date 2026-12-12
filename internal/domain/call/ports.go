package call

import (
	"context"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// Порты, нужные сценариям звонков (usecase call). Store реализует
// repository/memory; порты чтения — минимальные срезы уже существующих
// хранилищ repository/postgres (ChatRepo, ChatMemberRepo, UserRepo).

// Store — комнаты звонков в памяти процесса. Каждый метод атомарен: операция
// целиком выполняется под одной блокировкой, наружу отдаются только копии.
//
// Инварианты: один пользователь — не больше одного места на весь сервер;
// одно соединение — не больше одного места; в комнате не больше Capacity мест
// (вместе с гостями и удерживаемыми); закрытая комната удаляется из всех
// индексов. Ошибочная операция состояние не меняет.
//
// Исключение из «ошибка состояние не меняет»: JoinGuest, у которого уход
// прежнего места соединения закрыл саму комнату, возвращает ErrCallNotFound
// вместе с Result.Events закрытия — их нужно разослать.
//
// Операции соединения (Leave, SetMedia, StartScreen, StopScreen, AppendChat)
// ищут место по conn: комнаты callID нет — ErrCallNotFound; у соединения нет
// места в этой комнате — ErrNotInCall.
type Store interface {
	// Join занимает место пользователя в комнате чата. Комнаты нет: группа
	// создаёт её (CallStarted, затем PeerJoined), личный чат — ErrCallNotFound.
	// Мест нет — ErrRoomFull. Комната не в active (неотвеченный личный вызов)
	// — ErrCallNotActive, кроме звонящего: он возвращается в свой вызов (после
	// обрыва или с другой вкладки), его место заменяется, комната остаётся в
	// ringing. Прежнее место пользователя (или соединения) в
	// этой комнате заменяется (PeerLeft{replaced}), в другой — освобождается
	// (PeerLeft{left}, при необходимости CallEnded той комнаты; эти события
	// идут первыми).
	Join(in JoinInput) (JoinResult, error)
	// JoinGuest занимает место гостя p (ID из гостевой сессии) в групповой
	// комнате callID; нет такой — ErrCallNotFound, не active —
	// ErrCallNotActive. Место гостя с тем же ID (или того же соединения)
	// заменяется; любое другое прежнее место соединения освобождается как
	// уход. Вход (первый) и уход (left, lost) гостя пишут системные строки в
	// чат звонка; замена места (replaced) — нет.
	JoinGuest(callID ID, p Peer, now time.Time) (JoinResult, error)
	// Leave освобождает место соединения (PeerLeft{left}) и закрывает
	// комнату по Room.ShouldClose с причиной Room.LeaveEndReason.
	Leave(conn ConnID, callID ID, now time.Time) (Result, error)
	// RemoveUser выводит пользователя из комнаты чата, как Leave; места нет —
	// пустой Result.
	RemoveUser(chatID, userID int64, now time.Time) Result
	// ConnectionLost удерживает место оборвавшегося соединения: Reconnecting,
	// LostAt = now, ConnID очищается (PeerUpdated). Неизвестное соединение —
	// пустой Result.
	ConnectionLost(conn ConnID, now time.Time) Result
	// ExpireLost освобождает места, удерживаемые дольше ReconnectGrace
	// (PeerLeft{lost}); закрывшиеся так комнаты — с причиной
	// Room.LostEndReason (ended, у неотвеченного вызова — cancelled). Если
	// место потеряло связь до принятия вызова (LostAt < ActiveSince) и закрыло
	// уже active-комнату, CallEnded — Missed с MissedReason cancelled. Один
	// Result на затронутую комнату.
	ExpireLost(now time.Time) []Result
	// SetMedia меняет состояние микрофона (PeerUpdated; без изменений — без
	// событий).
	SetMedia(conn ConnID, callID ID, muted, micAvailable bool) (Result, error)
	// StartScreen отдаёт экран месту соединения по правилам Room.StartScreen
	// (ScreenChanged; повторный старт тем же — без событий).
	StartScreen(conn ConnID, callID ID) (Result, error)
	// StopScreen снимает показ места соединения (ScreenChanged, только если
	// показ был).
	StopScreen(conn ConnID, callID ID) (Result, error)
	// AppendChat добавляет текст в чат звонка: в личном звонке —
	// ErrChatForbidden; текст обрезается по краям и проверяется
	// ValidateChatText; повтор client_id — Added = false без событий.
	AppendChat(conn ConnID, callID ID, clientID ClientID, text string, now time.Time) (ChatResult, error)
	// Snapshot — копия комнаты по id.
	Snapshot(callID ID) (Snapshot, bool)
	// SnapshotByChat — копия комнаты чата.
	SnapshotByChat(chatID int64) (Snapshot, bool)
	// ChatHistory — копия чата звонка; нет комнаты — nil.
	ChatHistory(callID ID) []ChatMessage
	// Summaries — сводки по тем из chatIDs, где идёт звонок (комната в
	// active; неотвеченный вызов в сводку не попадает).
	Summaries(chatIDs []int64) []Summary
	// Seat — место соединения; удерживаемое после обрыва место по старому
	// соединению не находится.
	Seat(conn ConnID) (Seat, bool)
	// CloseAll закрывает все комнаты с причиной reason (остановка сервера):
	// по Result на комнату с единственным событием CallEnded, Remaining — все
	// места. LastUserID — первый по порядку входа пользователь комнаты (0 —
	// одни гости).
	CloseAll(reason EndReason, now time.Time) []Result

	// Личный вызов (api/PROTOCOL.md §4). Неотвеченный вызов — комната личного
	// чата в ringing с местом звонящего; у вызываемого места нет, он
	// индексируется отдельно («кому сейчас звонят»). Сводка (Summaries) такой
	// комнаты не показывает.

	// Invite начинает вызов: у звонящего (in.Peer.UserID) есть неотвеченный
	// вызов (входящий или исходящий) или в чате уже есть комната — ErrBusy,
	// ничего не меняется. У вызываемого есть другой неотвеченный вызов —
	// комната не создаётся, текущий звонок звонящего не трогается, а Events —
	// единственный CallEnded{busy, Missed} с местом звонящего в Remaining
	// (Room — nil, ошибки нет). Иначе прежнее место звонящего освобождается
	// (PeerLeft{left} и т. д. — первыми), создаётся комната в ringing с его
	// местом и событие RingStarted.
	Invite(in InviteInput) (JoinResult, error)
	// Accept принимает вызов callID местом p вызываемого (JoinedAt ставит
	// хранилище): комнаты нет или она не в ringing — ErrCallEnded; p.UserID не
	// вызываемый — ErrNotCallee. Прежнее место вызываемого освобождается
	// (события — первыми), комната переходит в active (ActiveSince = now),
	// события PeerJoined и CallAccepted.
	Accept(callID ID, p Peer, now time.Time) (JoinResult, error)
	// Decline отклоняет вызов callID с соединения conn вызываемого userID:
	// ошибки — как у Accept; комната закрывается CallEnded{declined, Missed,
	// CalleeConn: conn}.
	Decline(callID ID, userID int64, conn ConnID, now time.Time) (Result, error)
	// Cancel отменяет вызов callID звонящим userID: комнаты нет или она не в
	// ringing — ErrCallEnded; userID не звонящий — ErrNotInCall; комната
	// закрывается CallEnded{cancelled, Missed}.
	Cancel(callID ID, userID int64, now time.Time) (Result, error)
	// ExpireRinging закрывает вызовы, чей срок (RingExpiresAt) наступил к now:
	// CallEnded{no_answer, Missed}. Один Result на вызов.
	ExpireRinging(now time.Time) []Result
	// Ringing — неотвеченные вызовы, которые сейчас звонят пользователю
	// (ready.ringing).
	Ringing(userID int64) []Snapshot
}

// ChatReader читает чат (chat.ChatStore.Get): нет — chat.ErrChatNotFound.
type ChatReader interface {
	Get(ctx context.Context, chatID int64) (chat.Chat, error)
}

// MemberReader читает участие (chat.MemberStore.Get): не участник —
// chat.ErrNotMember.
type MemberReader interface {
	Get(ctx context.Context, chatID, userID int64) (chat.Member, error)
}

// UserReader читает профиль пользователя (user.UserRepository.ByID): нет —
// user.ErrNotFound.
type UserReader interface {
	ByID(ctx context.Context, id int64) (user.User, error)
}

// Порты сигнализации (usecase call.Signaling): кому рассылать и куда писать
// итог звонка.

// MemberLister — id участников чата для call.summary (chat.MemberStore.IDs):
// нет чата — chat.ErrChatNotFound.
type MemberLister interface {
	IDs(ctx context.Context, chatID int64) ([]int64, error)
}

// UserChatLister — id чатов, где состоит пользователь (для ready.calls).
type UserChatLister interface {
	ChatIDs(ctx context.Context, userID int64) ([]int64, error)
}

// CallRecorder пишет итог звонка системным сообщением в чат и рассылает
// message.new (usecase chat.Service.AddCallRecord): вставка сериализована
// с обычными сообщениями блокировкой строки чата.
type CallRecorder interface {
	AddCallRecord(ctx context.Context, chatID, authorID int64, ev chat.SystemEvent) error
}
