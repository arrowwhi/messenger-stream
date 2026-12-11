package chat

import (
	"sort"
	"strings"
)

// ValidationError — ошибки проверки полей запроса сценариев переписки: имя
// поля контракта → ошибка из пакета field (field.ErrNotFound, field.ErrSelf…).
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

// FieldError — ошибка одного поля.
func FieldError(name string, err error) error {
	return &ValidationError{Fields: map[string]error{name: err}}
}
