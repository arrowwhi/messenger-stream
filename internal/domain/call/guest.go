package call

import (
	"errors"
	"time"
)

// Гостевой доступ к звонку (api/PROTOCOL.md §5.4, §8). Ссылка живёт в
// комнате (Room.GuestLink) и гаснет вместе с ней; сессии гостей хранятся
// отдельно (GuestTokenStore) по SHA-256 токена. Порты нужны сценариям
// usecase guest и реализуются repository/memory.

// Ошибки гостевого доступа.
var (
	// ErrGuestLinkInvalid — ссылки нет: не было, отозвана или звонок закончился.
	ErrGuestLinkInvalid = errors.New("guest link is invalid")
	// ErrGroupOnly — гостевая ссылка бывает только у группового звонка.
	ErrGroupOnly = errors.New("guest link is available only in a group call")
	// ErrGuestTokenExists — токен или место с таким id уже выданы.
	ErrGuestTokenExists = errors.New("guest token already exists")
)

// GuestRooms — операции с комнатами, нужные гостевому доступу. Как и Store,
// каждый метод атомарен и отдаёт только копии; ошибочная операция состояние не
// меняет.
//
// Операции со ссылкой по чату (CreateGuestLink, RevokeGuestLink) доступны
// только пользователю с местом в комнате этого чата (в том числе
// удерживаемым после обрыва): комнаты нет или у пользователя в ней нет места —
// ErrNotInCall.
type GuestRooms interface {
	// Snapshot — копия комнаты по id.
	Snapshot(callID ID) (Snapshot, bool)
	// SnapshotByChat — копия комнаты чата.
	SnapshotByChat(chatID int64) (Snapshot, bool)
	// CreateGuestLink ставит комнате чата ссылку link (CallID проставляет
	// хранилище). Идемпотентно: если ссылка уже есть, возвращается снимок с
	// ней и created = false, link отбрасывается. Личный звонок — ErrGroupOnly,
	// комната не в active — ErrCallNotActive, токен занят другой комнатой —
	// ErrGuestTokenExists.
	CreateGuestLink(chatID, userID int64, link GuestLink) (snap Snapshot, created bool, err error)
	// RevokeGuestLink снимает ссылку комнаты чата. Идемпотентно: ссылки не
	// было — revoked = false. Вошедших гостей не трогает.
	RevokeGuestLink(chatID, userID int64) (snap Snapshot, revoked bool, err error)
	// SnapshotByGuestLink — копия комнаты по токену её действующей ссылки.
	SnapshotByGuestLink(token string) (Snapshot, bool)
}

// GuestTokenStore — сессии гостей в памяти процесса: SHA-256 токена →
// GuestSession. Сам токен хранилище не видит. Методы потокобезопасны.
type GuestTokenStore interface {
	// Issue сохраняет сессию; хеш или место уже заняты — ErrGuestTokenExists.
	Issue(s GuestSession) error
	// Lookup — сессия по хешу токена (в том числе истёкшая: срок проверяет
	// сценарий).
	Lookup(hash [32]byte) (GuestSession, bool)
	// Revoke удаляет сессию по хешу токена; false — её не было.
	Revoke(hash [32]byte) bool
	// RevokePeer удаляет сессию места peer; false — её не было.
	RevokePeer(peer PeerID) bool
	// RevokeCall удаляет все сессии звонка и возвращает их число.
	RevokeCall(callID ID) int
	// DeleteExpired удаляет сессии со сроком не позже now и возвращает их число.
	DeleteExpired(now time.Time) int
	// CallIDs — звонки, у которых есть сессии (для уборки закрытых комнат).
	CallIDs() []ID
}

// GuestLinkChanged — гостевую ссылку комнаты создали или отозвали (Link nil):
// пользователям в звонке уходит call.guest_link. BaseURL — внешний адрес
// сервиса (PUBLIC_URL) для полного адреса ссылки.
type GuestLinkChanged struct {
	CallID  ID
	Link    *GuestLink
	BaseURL string
}

// RealtimeEvent — маркер domain/realtime.Event.
func (GuestLinkChanged) RealtimeEvent() {}
