package call

import (
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// Snapshot — копия комнаты после операции, без чата. Ничего не делит с
// комнатой в хранилище: её можно читать без блокировок.
type Snapshot struct {
	ID     ID
	ChatID int64
	Kind   Kind
	State  State
	Title  string
	// StartedAt — начало разговора (Room.ConversationStart).
	StartedAt time.Time
	Peers     []Peer
	// ScreenPeerID — кто показывает экран; пусто — никто.
	ScreenPeerID PeerID
	// GuestLink — копия ссылки; nil — ссылки нет.
	GuestLink *GuestLink
	// CallerID, CalleeID, RingExpiresAt — личный вызов (см. Room).
	CallerID      int64
	CalleeID      int64
	RingExpiresAt time.Time
}

// Summary — сводка звонка для участников чата.
func (s Snapshot) Summary() Summary {
	participants := make([]Participant, 0, len(s.Peers))
	for _, p := range s.Peers {
		participants = append(participants, Participant{
			PeerID: p.ID, UserID: p.UserID, Name: p.Name, IsGuest: p.IsGuest,
		})
	}
	return Summary{
		CallID:       s.ID,
		ChatID:       s.ChatID,
		Kind:         s.Kind,
		Participants: participants,
		StartedAt:    s.StartedAt,
	}
}

// Result — итог операции над комнатами.
//
// Room — снимок комнаты, над которой выполнена операция (для Join — комнаты,
// куда вошли); nil — комната закрылась или операция ни одной комнаты не
// затронула (неизвестное соединение, у пользователя нет места).
//
// Events — события в порядке рассылки. Операция может затронуть две комнаты:
// вход в другую комнату сначала выводит из прежней, и события прежней комнаты
// (PeerLeft{left}, ScreenChanged, ChatMessageAdded, CallEnded) идут первыми,
// за ними — события новой. Комнату события определяет его CallID (у
// CallStarted — Summary.CallID).
type Result struct {
	Room   *Snapshot
	Events []Event
}

// JoinResult — итог входа: Self — занятое место (с новым PeerID), Chat — копия
// чата звонка для CallState.chat (в личном звонке пуст).
type JoinResult struct {
	Result
	Self Peer
	Chat []ChatMessage
}

// ChatResult — итог отправки в чат звонка. Added = false — повтор того же
// client_id от того же места: Message — сохранённое ранее, событий нет, нужен
// только ack.
type ChatResult struct {
	Result
	Message ChatMessage
	Added   bool
}

// Seat — место соединения: в какой комнате и каким участником.
type Seat struct {
	CallID ID
	ChatID int64
	Peer   Peer
}

// Event — доменное событие звонка; транспорт переводит его в кадры call.*.
// Набор закрыт: реализуют только типы этого пакета.
type Event interface{ callEvent() }

// CallStarted — комната создана (первый вход в групповой звонок).
type CallStarted struct{ Summary Summary }

// PeerJoined — участник занял место.
type PeerJoined struct {
	CallID ID
	ChatID int64
	Peer   Peer
}

// PeerLeft — участник освободил место. Peer — с ConnID ушедшего места: при
// замене (replaced) уведомление нужно и старому соединению. У места,
// удерживавшегося после обрыва, ConnID пуст.
type PeerLeft struct {
	CallID ID
	ChatID int64
	Peer   Peer
	Reason LeftReason
}

// PeerUpdated — изменилось состояние участника (микрофон, переподключение).
type PeerUpdated struct {
	CallID ID
	Peer   Peer
}

// ScreenChanged — сменился показывающий экран; пустой PeerID — никто.
type ScreenChanged struct {
	CallID ID
	PeerID PeerID
}

// ChatMessageAdded — в чат звонка добавлено сообщение (текст или системная
// строка о госте).
type ChatMessageAdded struct {
	CallID  ID
	Message ChatMessage
}

// CallEnded — комната закрыта и удалена. LastUserID — пользователь, чей уход
// закрыл комнату (автор системного call_ended в чате); Remaining — места,
// которые ещё были в комнате (им нужен call.ended).
//
// Личный вызов: CallerID и CalleeID — звонящий и вызываемый; Missed —
// разговор не состоялся: в чат пишется call_missed {MissedReason или Reason}
// с автором-звонящим, а не call_ended, в call.ended нет duration_sec.
// Ringing — комната закрылась неотвеченной: сводки call.summary нет (её и
// не было), у вызываемого места в комнате нет — кадр ему шлют по CalleeID.
// Missed без Ringing — вызов приняли, пока звонящий был без связи, и он не
// вернулся (ExpireLost): кадры — как у обычного закрытия, запись —
// call_missed {cancelled}. CalleeConn — соединение вызываемого, которое
// закрыло вызов (call.decline): ему кадр не нужен, остальным его вкладкам —
// declined_elsewhere.
type CallEnded struct {
	CallID     ID
	ChatID     int64
	Kind       Kind
	Reason     EndReason
	Duration   time.Duration
	LastUserID int64
	Remaining  []Peer
	CallerID   int64
	CalleeID   int64
	Missed     bool
	Ringing    bool
	// MissedReason — причина записи call_missed, если она не Reason.
	MissedReason EndReason
	CalleeConn   ConnID
}

// RingStarted — начался личный вызов (call.invite): всем соединениям
// вызываемого CalleeID — call.ring от From, истекает в ExpiresAt. Комната с
// местом звонящего уже создана (ringing); участникам чата о ней не
// сообщается, пока вызов не принят.
type RingStarted struct {
	CallID    ID
	ChatID    int64
	CallerID  int64
	CalleeID  int64
	From      user.User
	ExpiresAt time.Time
}

// CallAccepted — вызов принят с соединения Conn вызываемого CalleeID:
// комната перешла в active (ему предшествует PeerJoined вызываемого).
// Звонящему — новый call.state, остальным вкладкам вызываемого —
// call.ended {answered_elsewhere}.
type CallAccepted struct {
	CallID   ID
	ChatID   int64
	CallerID int64
	CalleeID int64
	Conn     ConnID
}

func (CallStarted) callEvent()      {}
func (PeerJoined) callEvent()       {}
func (PeerLeft) callEvent()         {}
func (PeerUpdated) callEvent()      {}
func (ScreenChanged) callEvent()    {}
func (ChatMessageAdded) callEvent() {}
func (CallEnded) callEvent()        {}
func (RingStarted) callEvent()      {}
func (CallAccepted) callEvent()     {}

// События, у которых есть кадр протокола, — ещё и realtime.Event (маркер
// RealtimeEvent): сигнализация (usecase call) публикует их как есть.
// CallStarted кадра не имеет — участники чата узнают о звонке из call.summary.

// RealtimeEvent — маркер realtime.Event: call.peer.joined.
func (PeerJoined) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event: call.peer.left.
func (PeerLeft) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event: call.peer.updated.
func (PeerUpdated) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event: call.screen.
func (ScreenChanged) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event: call.chat.
func (ChatMessageAdded) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event: call.ended.
func (CallEnded) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event: call.ring.
func (RingStarted) RealtimeEvent() {}

// JoinInput — вход пользователя в комнату чата. Kind и Title нужны, только
// если комната создаётся; NewCallID — её идентификатор. Peer — новое место
// (ID, UserID, Name, ConnID, состояние микрофона); JoinedAt ставит хранилище.
type JoinInput struct {
	ChatID    int64
	Kind      Kind
	Title     string
	Peer      Peer
	Now       time.Time
	NewCallID ID
}

// InviteInput — личный вызов (call.invite) в чате ChatID: Peer — место
// звонящего (как в JoinInput), CalleeID — вызываемый, From — профиль
// звонящего для call.ring, RingExpiresAt — срок вызова, NewCallID —
// идентификатор комнаты.
type InviteInput struct {
	ChatID        int64
	CalleeID      int64
	Peer          Peer
	From          user.User
	Now           time.Time
	RingExpiresAt time.Time
	NewCallID     ID
}
