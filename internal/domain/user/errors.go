package user

import (
	"errors"
	"sort"
	"strings"
)

// Доменные ошибки сценариев доступа. Транспорт переводит их в коды контракта
// (api/openapi.yaml), репозитории — возвращают вместо ошибок драйвера.
var (
	// ErrNotFound — пользователя, сессии или инвайта нет (или он чужой).
	ErrNotFound = errors.New("not found")
	// ErrLoginTaken — логин уже занят.
	ErrLoginTaken = errors.New("login is taken")
	// ErrInvalidCredentials — неверный логин или пароль (неразличимо).
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrInviteInvalid — инвайт не существует, использован или отозван (неразличимо).
	ErrInviteInvalid = errors.New("invite is invalid")
	// ErrInviteUsed — инвайт уже использован, отозвать нельзя.
	ErrInviteUsed = errors.New("invite is already used")
	// ErrInviteLimit — у пользователя уже MaxActiveInvites активных инвайтов.
	ErrInviteLimit = errors.New("active invite limit reached")
	// ErrUnauthorized — нет действующей сессии.
	ErrUnauthorized = errors.New("unauthorized")
)

// ValidationError — ошибки проверки полей запроса: имя поля контракта →
// ошибка из пакета field (field.ErrTooShort…).
type ValidationError struct {
	Fields map[string]error
}

// Error перечисляет поля в стабильном порядке; значения полей в текст не попадают.
func (e *ValidationError) Error() string {
	names := make([]string, 0, len(e.Fields))
	for name, err := range e.Fields {
		names = append(names, name+": "+err.Error())
	}
	sort.Strings(names)
	return "validation failed: " + strings.Join(names, ", ")
}

// Fields собирает ValidationError из пар «поле → ошибка», пропуская nil.
// Если ошибок нет, возвращает nil.
func Fields(pairs map[string]error) error {
	out := make(map[string]error, len(pairs))
	for name, err := range pairs {
		if err != nil {
			out[name] = err
		}
	}
	if len(out) == 0 {
		return nil
	}
	return &ValidationError{Fields: out}
}
