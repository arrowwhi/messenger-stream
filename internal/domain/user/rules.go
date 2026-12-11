package user

import (
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

// Лимиты из контракта API (api/openapi.yaml, раздел «Лимиты длины»).
const (
	LoginMinLen = 3
	LoginMaxLen = 32
	NameMaxLen  = 64
	EmailMaxLen = 254
	// PasswordMinLen — в символах Unicode.
	PasswordMinLen = 8
	// PasswordMaxLen — в байтах: bcrypt игнорирует всё после 72-го байта.
	PasswordMaxLen = 72

	// SessionTTL — срок сессии; продлевается при использовании.
	SessionTTL = 30 * 24 * time.Hour
	// MaxActiveInvites — сколько активных инвайтов может быть у пользователя.
	MaxActiveInvites = 20
)

// NormalizeLogin обрезает пробелы и приводит логин к нижнему регистру.
func NormalizeLogin(login string) string {
	return strings.ToLower(strings.TrimSpace(login))
}

// ValidateLogin проверяет уже нормализованный логин: 3–32 символа из [a-z0-9_].
func ValidateLogin(login string) error {
	for i := range len(login) {
		c := login[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return field.ErrInvalidFormat
		}
	}
	// Все символы однобайтовые, поэтому длина в символах равна длине в байтах.
	return field.Length(login, LoginMinLen, LoginMaxLen)
}

// NormalizeName обрезает крайние пробелы в имени.
func NormalizeName(name string) string {
	return strings.TrimSpace(name)
}

// ValidateName проверяет нормализованное имя пользователя: 1–64 символа.
func ValidateName(name string) error {
	return field.Length(name, 1, NameMaxLen)
}

// ValidatePassword проверяет длину пароля: не меньше 8 символов Unicode
// (как minLength в схеме) и не больше 72 байт в UTF-8 (предел bcrypt).
func ValidatePassword(password string) error {
	switch {
	case password == "":
		return field.ErrRequired
	case utf8.RuneCountInString(password) < PasswordMinLen:
		return field.ErrTooShort
	case len(password) > PasswordMaxLen:
		return field.ErrTooLong
	}
	return nil
}

// ValidateEmail проверяет необязательный email: пустая строка допустима.
// Кроме простых правил (одна @, непустые части, точка в домене, без пробелов)
// адрес обязан разбираться net/mail ровно в самого себя — без отображаемого
// имени («Анна <a@b.org>»), кавычек и прочих форм RFC 5322. Это же условие
// проверяет сериализация email в JSON (openapi_types.Email), поэтому всё, что
// прошло проверку и попало в базу, можно отдать в ответе.
func ValidateEmail(email string) error {
	if email == "" {
		return nil
	}
	if utf8.RuneCountInString(email) > EmailMaxLen {
		return field.ErrTooLong
	}
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") ||
		!strings.Contains(domain, ".") || strings.ContainsAny(email, " \t\r\n") {
		return field.ErrInvalidFormat
	}
	if addr, err := mail.ParseAddress(email); err != nil || addr.Name != "" || addr.Address != email {
		return field.ErrInvalidFormat
	}
	return nil
}
