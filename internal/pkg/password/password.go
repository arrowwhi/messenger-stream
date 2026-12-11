// Package password — хеширование паролей bcrypt, реализация порта
// user.PasswordHasher.
//
// Стоимость по умолчанию — 12 (DefaultCost): сотни миллисекунд на слабом ядре,
// почти без памяти. Стоимость задаётся конструктором, чтобы тесты могли взять
// минимальную (bcrypt.MinCost).
package password

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

// DefaultCost — стоимость bcrypt в проде.
const DefaultCost = 12

// MinCost — минимальная стоимость bcrypt, только для тестов.
const MinCost = bcrypt.MinCost

// Hasher хеширует и сверяет пароли bcrypt.
type Hasher struct {
	cost int
}

var _ user.PasswordHasher = (*Hasher)(nil)

// New создаёт Hasher с заданной стоимостью (bcrypt.MinCost…bcrypt.MaxCost).
func New(cost int) (*Hasher, error) {
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		return nil, fmt.Errorf("bcrypt cost %d is out of range %d..%d", cost, bcrypt.MinCost, bcrypt.MaxCost)
	}
	return &Hasher{cost: cost}, nil
}

// Hash возвращает bcrypt-хеш. Пароль длиннее 72 байт — ошибка (длину заранее
// проверяет домен, user.ValidatePassword).
func (h *Hasher) Hash(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), h.cost)
	if err != nil {
		return "", fmt.Errorf("bcrypt hash: %w", err)
	}
	return string(hash), nil
}

// Compare сверяет пароль с хешем. Несовпадение — user.ErrInvalidCredentials;
// испорченный хеш — другая ошибка (это авария, а не неверный пароль).
func (h *Hasher) Compare(hash, password string) error {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	switch {
	case err == nil:
		return nil
	case errors.Is(err, bcrypt.ErrMismatchedHashAndPassword):
		return user.ErrInvalidCredentials
	default:
		return fmt.Errorf("bcrypt compare: %w", err)
	}
}
