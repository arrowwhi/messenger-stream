package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -destination=mocks/ports.go -package=mocks github.com/arrowwhi/messenger-stream/internal/domain/user UserRepository,SessionRepository,InviteRepository,Transactor,PasswordHasher

const (
	// sessionTokenBytes — длина случайного токена сессии.
	sessionTokenBytes = 32
	// inviteCodeBytes — длина случайной части кода инвайта: 16 байт дают 22
	// символа base64url, что укладывается в CHECK ^[A-Za-z0-9_-]{16,64}$.
	inviteCodeBytes = 16
	// renewInterval — сессия продлевается не чаще раза в это время.
	renewInterval = 24 * time.Hour
	// dummyPassword хешируется при старте; с этим хешем сверяется пароль, когда
	// пользователя нет, — чтобы время ответа не выдавало существование логина.
	dummyPassword = "stream-dummy-password-for-constant-time" //nolint:gosec // не секрет: хеш нужен только для выравнивания времени
)

// ErrInvalidCursor — курсор страницы испорчен или от другого списка.
var ErrInvalidCursor = errors.New("invalid cursor")

// Deps — зависимости сервиса. Now и Random можно не задавать: по умолчанию
// time.Now и crypto/rand.
type Deps struct {
	Users    user.UserRepository
	Sessions user.SessionRepository
	Invites  user.InviteRepository
	Tx       user.Transactor
	Hasher   user.PasswordHasher
	// Now — часы (UTC не обязателен).
	Now func() time.Time
	// Random возвращает n случайных байт в base64url без выравнивания
	// (токены сессий и коды инвайтов).
	Random func(n int) (string, error)
}

// Service — сценарии доступа: регистрация, вход, сессии, профиль, инвайты,
// список пользователей и команды администратора.
type Service struct {
	users    user.UserRepository
	sessions user.SessionRepository
	invites  user.InviteRepository
	tx       user.Transactor
	hasher   user.PasswordHasher
	now      func() time.Time
	random   func(n int) (string, error)

	// dummyHash — хеш dummyPassword той же стоимости, что у настоящих паролей.
	dummyHash string
}

// NewService собирает сервис и заранее считает фиктивный хеш для входа с
// несуществующим логином (один вызов bcrypt при старте).
func NewService(d Deps) (*Service, error) {
	if d.Users == nil || d.Sessions == nil || d.Invites == nil || d.Tx == nil || d.Hasher == nil {
		return nil, errors.New("auth: all repositories, transactor and hasher are required")
	}
	s := &Service{
		users:    d.Users,
		sessions: d.Sessions,
		invites:  d.Invites,
		tx:       d.Tx,
		hasher:   d.Hasher,
		now:      d.Now,
		random:   d.Random,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.random == nil {
		s.random = RandomString
	}
	hash, err := d.Hasher.Hash(dummyPassword)
	if err != nil {
		return nil, fmt.Errorf("auth: dummy hash: %w", err)
	}
	s.dummyHash = hash
	return s, nil
}

// RandomString возвращает n байт из crypto/rand в base64url без выравнивания.
func RandomString(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("read random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken — SHA-256 токена сессии: в базе хранится только он.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Authenticated — результат входа или регистрации: пользователь и новая
// сессия. Token — секрет для cookie, в базе его нет.
type Authenticated struct {
	User    user.User
	Session user.Session
	Token   string
}

// newSession готовит сессию пользователя: токен генерируется здесь, вне
// транзакции (fn транзакции может повториться, а токен должен быть один).
func (s *Service) newSession(userID int64) (user.Session, string, error) {
	token, err := s.random(sessionTokenBytes)
	if err != nil {
		return user.Session{}, "", fmt.Errorf("session token: %w", err)
	}
	now := s.now()
	return user.Session{
		UserID:     userID,
		TokenHash:  HashToken(token),
		LastSeenAt: now,
		ExpiresAt:  now.Add(user.SessionTTL),
	}, token, nil
}
