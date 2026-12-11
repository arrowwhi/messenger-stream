package user

import (
	"context"
	"time"
)

// Порты хранилищ и служб, нужные сценариям доступа (usecase auth). Реализации —
// в repository/postgres и pkg/password. Все методы принимают ctx, в котором
// может ехать транзакция (см. Transactor).

// UserSearch — параметры списка пользователей.
type UserSearch struct {
	// ExcludeID — кого не показывать (текущий пользователь).
	ExcludeID int64
	// Query — подстрока имени или логина без учёта регистра; пусто — все.
	Query string
	// After — ключ последней строки предыдущей страницы; nil — с начала.
	After *UserKey
	// Limit — сколько строк вернуть.
	Limit int
}

// UserKey — позиция в списке пользователей: сортировка по имени без учёта
// регистра, при равных именах — по id.
type UserKey struct {
	// Name — имя пользователя как есть; к нижнему регистру его приводит хранилище.
	Name string
	ID   int64
}

// ProfileUpdate — изменение профиля: nil — поле не меняется. Пустой Email
// удаляет email.
type ProfileUpdate struct {
	Name  *string
	Email *string
}

// InviteWithUser — инвайт вместе с профилем зарегистрировавшегося (nil у
// активного и у инвайта, чей пользователь удалён вручную).
type InviteWithUser struct {
	Invite Invite
	UsedBy *User
}

// UserRepository — хранилище пользователей.
type UserRepository interface {
	// Create сохраняет нового пользователя и возвращает его с ID и CreatedAt.
	// Занятый логин — ErrLoginTaken.
	Create(ctx context.Context, u User) (User, error)
	// ByID — ErrNotFound, если нет.
	ByID(ctx context.Context, id int64) (User, error)
	// ByLogin ищет по нормализованному логину; ErrNotFound, если нет.
	ByLogin(ctx context.Context, login string) (User, error)
	// ByIDs возвращает пользователей в порядке ids; несуществующие пропускаются.
	ByIDs(ctx context.Context, ids []int64) ([]User, error)
	// Search — страница пользователей без s.ExcludeID, отсортированная по
	// UserKey; не больше s.Limit строк.
	Search(ctx context.Context, s UserSearch) ([]User, error)
	// UpdateProfile меняет только переданные поля и возвращает профиль;
	// ErrNotFound, если пользователя нет.
	UpdateProfile(ctx context.Context, id int64, upd ProfileUpdate) (User, error)
	// SetPasswordHash меняет хеш пароля; ErrNotFound, если пользователя нет.
	SetPasswordHash(ctx context.Context, id int64, hash string) error
}

// SessionRepository — хранилище сессий.
type SessionRepository interface {
	// Create сохраняет сессию и возвращает её с ID и CreatedAt.
	Create(ctx context.Context, s Session) (Session, error)
	// ByTokenHash — ErrNotFound, если нет.
	ByTokenHash(ctx context.Context, hash []byte) (Session, error)
	// Touch продлевает сессию: last_seen_at и expires_at.
	Touch(ctx context.Context, id int64, lastSeenAt, expiresAt time.Time) error
	// Delete удаляет одну сессию; отсутствие — не ошибка.
	Delete(ctx context.Context, id int64) error
	// DeleteByUser удаляет все сессии пользователя.
	DeleteByUser(ctx context.Context, userID int64) error
	// DeleteExpired удаляет сессии с expires_at <= now и возвращает их число.
	DeleteExpired(ctx context.Context, now time.Time) (int64, error)
	// ActiveIDs — те из ids, сессии которых есть и не истекли к now
	// (expires_at > now); порядок не задан. Пустой ids — пустой ответ.
	ActiveIDs(ctx context.Context, ids []int64, now time.Time) ([]int64, error)
}

// InviteRepository — хранилище инвайтов.
type InviteRepository interface {
	// Create создаёт активный инвайт, атомарно проверяя лимит MaxActiveInvites
	// у автора (без гонки параллельных вставок); превышение — ErrInviteLimit.
	Create(ctx context.Context, createdBy int64, code string) (Invite, error)
	// ByCode — инвайт в любом состоянии; ErrNotFound, если нет.
	ByCode(ctx context.Context, code string) (Invite, error)
	// ListByCreator — активные и использованные инвайты автора (без
	// отозванных), новые первыми; beforeID > 0 — только с id < beforeID.
	ListByCreator(ctx context.Context, createdBy, beforeID int64, limit int) ([]InviteWithUser, error)
	// Revoke отзывает активный инвайт автора. Чужой, несуществующий или уже
	// отозванный — ErrNotFound; использованный — ErrInviteUsed.
	Revoke(ctx context.Context, id, createdBy int64, at time.Time) error
	// LockActiveByCode блокирует строку активного инвайта до конца транзакции
	// (SELECT … FOR UPDATE). Неактивный или несуществующий — ErrInviteInvalid.
	LockActiveByCode(ctx context.Context, code string) (Invite, error)
	// MarkUsed отмечает инвайт использованным пользователем userID.
	MarkUsed(ctx context.Context, id, userID int64, at time.Time) error
}

// Transactor выполняет fn в транзакции: репозитории, вызванные с ctx из fn,
// работают в ней. fn может быть вызвана повторно (serialization failure,
// deadlock), поэтому внутри — только работа с базой, без побочных эффектов.
type Transactor interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// PasswordHasher хеширует и сверяет пароли.
type PasswordHasher interface {
	// Hash возвращает хеш пароля.
	Hash(password string) (string, error)
	// Compare сверяет пароль с хешем: несовпадение — ErrInvalidCredentials.
	Compare(hash, password string) error
}
