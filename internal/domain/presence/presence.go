package presence

import "time"

// Status — статус присутствия одного пользователя.
type Status struct {
	UserID int64
	Online bool
	// LastSeenAt — когда был в сети в последний раз. Нулевое — в сети или ни
	// разу не заходил.
	LastSeenAt time.Time
}

// Changed — статус пользователя изменился (вошёл или вышел после паузы):
// presence.changed. Рассылается его соседям по чатам.
type Changed struct {
	Status Status
}

// Snapshot — статусы всех соседей получателя по чатам: presence.snapshot.
// Полностью заменяет состояние присутствия на клиенте.
type Snapshot struct {
	Users []Status
}

// RealtimeEvent — маркер realtime.Event.
func (Changed) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event.
func (Snapshot) RealtimeEvent() {}

// Contact — сосед по чатам и его last_seen_at из хранилища (нулевое — ни разу
// не заходил или ещё не записано).
type Contact struct {
	UserID     int64
	LastSeenAt time.Time
}
