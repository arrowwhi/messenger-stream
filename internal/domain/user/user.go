package user

import "time"

// User — зарегистрированный пользователь.
type User struct {
	ID    int64
	Login string // в нижнем регистре, см. NormalizeLogin
	Name  string
	// Email — пустая строка, если не указан.
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}

// Session — сессия входа. Сам токен живёт только в cookie; в базе — его SHA-256.
type Session struct {
	ID         int64
	UserID     int64
	TokenHash  []byte
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// Expired сообщает, истекла ли сессия к моменту now.
func (s Session) Expired(now time.Time) bool {
	return !now.Before(s.ExpiresAt)
}

// InviteStatus — состояние инвайта, видимое автору.
type InviteStatus string

const (
	InviteActive  InviteStatus = "active"
	InviteUsed    InviteStatus = "used"
	InviteRevoked InviteStatus = "revoked"
)

// Invite — одноразовое приглашение.
type Invite struct {
	ID        int64
	Code      string
	CreatedBy int64
	CreatedAt time.Time
	// UsedBy — кто зарегистрировался (0 — никто); UsedAt — когда.
	UsedBy    int64
	UsedAt    *time.Time
	RevokedAt *time.Time
}

// Status вычисляет состояние инвайта. Отзыв проверяется первым: отозванный
// инвайт уже не может быть использован, а использованный — отозван.
func (i Invite) Status() InviteStatus {
	switch {
	case i.RevokedAt != nil:
		return InviteRevoked
	case i.UsedAt != nil:
		return InviteUsed
	default:
		return InviteActive
	}
}
