package user_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

func TestNormalizeAndValidateLogin(t *testing.T) {
	tests := []struct {
		in   string
		want error
	}{
		{"anna", nil},
		{"  Anna_01 ", nil},
		{"", field.ErrRequired},
		{"ab", field.ErrTooShort},
		{strings.Repeat("a", 32), nil},
		{strings.Repeat("a", 33), field.ErrTooLong},
		{"anna-s", field.ErrInvalidFormat},
		{"анна", field.ErrInvalidFormat},
		{"an na", field.ErrInvalidFormat},
	}
	for _, tt := range tests {
		got := user.ValidateLogin(user.NormalizeLogin(tt.in))
		if !errors.Is(got, tt.want) {
			t.Errorf("ValidateLogin(Normalize(%q)) = %v, want %v", tt.in, got, tt.want)
		}
	}
	if got := user.NormalizeLogin("  Anna_01 "); got != "anna_01" {
		t.Errorf("NormalizeLogin = %q, want anna_01", got)
	}
}

func TestValidateName(t *testing.T) {
	tests := []struct {
		in   string
		want error
	}{
		{"Анна Смирнова", nil},
		{"   ", field.ErrRequired},
		{strings.Repeat("я", 64), nil},
		{strings.Repeat("я", 65), field.ErrTooLong},
	}
	for _, tt := range tests {
		if got := user.ValidateName(user.NormalizeName(tt.in)); !errors.Is(got, tt.want) {
			t.Errorf("ValidateName(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	tests := []struct {
		in   string
		want error
	}{
		{"", field.ErrRequired},
		{"1234567", field.ErrTooShort},
		{"12345678", nil},
		{strings.Repeat("x", 72), nil},
		{strings.Repeat("x", 73), field.ErrTooLong},
		// 36 двухбайтовых символов = 72 байта — ещё можно; 37 — уже нет.
		{strings.Repeat("ж", 36), nil},
		{strings.Repeat("ж", 37), field.ErrTooLong},
		// Минимум — в символах: 4 двухбайтовых символа = 8 байт, но коротко.
		{"абвг", field.ErrTooShort},
		{"абвгдеё", field.ErrTooShort},
		{"абвгдеёж", nil},
		// 18 четырёхбайтовых символов = 72 байта — можно; 19 = 76 байт — нет.
		{strings.Repeat("😀", 18), nil},
		{strings.Repeat("😀", 19), field.ErrTooLong},
	}
	for _, tt := range tests {
		if got := user.ValidatePassword(tt.in); !errors.Is(got, tt.want) {
			t.Errorf("ValidatePassword(len %d) = %v, want %v", len(tt.in), got, tt.want)
		}
	}
}

func TestValidateEmail(t *testing.T) {
	tests := []struct {
		in   string
		want error
	}{
		{"", nil},
		{"anna@example.org", nil},
		{"anna", field.ErrInvalidFormat},
		{"@example.org", field.ErrInvalidFormat},
		{"anna@localhost", field.ErrInvalidFormat},
		{"a@b@c.org", field.ErrInvalidFormat},
		{"an na@example.org", field.ErrInvalidFormat},
		{"anna.smirnova+tag@mail.example.org", nil},
		{"a_b-c@sub.example.co.uk", nil},
		{"ANNA@Example.ORG", nil},
		// Проходят простые правила, но не net/mail: раньше сохранялись и ломали
		// сериализацию ответа (500 на /api/me и входе).
		{"user@example.org.", field.ErrInvalidFormat},
		{"a..b@example.org", field.ErrInvalidFormat},
		{"a,b@example.org", field.ErrInvalidFormat},
		{".anna@example.org", field.ErrInvalidFormat},
		{"anna.@example.org", field.ErrInvalidFormat},
		{"anna@exa..mple.org", field.ErrInvalidFormat},
		{"a(b)@example.org", field.ErrInvalidFormat},
		{"<anna@example.org>", field.ErrInvalidFormat},
		{"Anna<anna@example.org>", field.ErrInvalidFormat},
		{`"anna"@example.org`, field.ErrInvalidFormat},
		{"anna@[127.0.0.1].org", field.ErrInvalidFormat},
		{strings.Repeat("a", 250) + "@b.org", field.ErrTooLong},
	}
	for _, tt := range tests {
		if got := user.ValidateEmail(tt.in); !errors.Is(got, tt.want) {
			t.Errorf("ValidateEmail(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestInviteStatus(t *testing.T) {
	now := time.Now()
	if got := (user.Invite{}).Status(); got != user.InviteActive {
		t.Errorf("new invite status = %q, want active", got)
	}
	if got := (user.Invite{UsedBy: 2, UsedAt: &now}).Status(); got != user.InviteUsed {
		t.Errorf("used invite status = %q, want used", got)
	}
	if got := (user.Invite{RevokedAt: &now}).Status(); got != user.InviteRevoked {
		t.Errorf("revoked invite status = %q, want revoked", got)
	}
}

func TestSessionExpired(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	s := user.Session{ExpiresAt: now.Add(user.SessionTTL)}
	if s.Expired(now) {
		t.Error("fresh session reported as expired")
	}
	if !s.Expired(now.Add(user.SessionTTL)) {
		t.Error("session at ExpiresAt must be expired")
	}
}
