package password_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
)

func TestHasher(t *testing.T) {
	h, err := password.New(password.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	hash, err := h.Hash("correct-horse")
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if strings.Contains(hash, "correct-horse") {
		t.Fatal("hash contains the password")
	}
	if err := h.Compare(hash, "correct-horse"); err != nil {
		t.Errorf("Compare(right password) = %v", err)
	}
	if err := h.Compare(hash, "wrong-horse"); !errors.Is(err, user.ErrInvalidCredentials) {
		t.Errorf("Compare(wrong password) = %v, want ErrInvalidCredentials", err)
	}
	if err := h.Compare("not-a-hash", "x"); err == nil || errors.Is(err, user.ErrInvalidCredentials) {
		t.Errorf("Compare(broken hash) = %v, want internal error", err)
	}
	if _, err := h.Hash(strings.Repeat("x", 73)); err == nil {
		t.Error("Hash must reject passwords longer than 72 bytes")
	}
}

func TestNewCostRange(t *testing.T) {
	if _, err := password.New(password.DefaultCost); err != nil {
		t.Errorf("New(DefaultCost) = %v", err)
	}
	if _, err := password.New(1); err == nil {
		t.Error("New(1) must fail")
	}
	if _, err := password.New(100); err == nil {
		t.Error("New(100) must fail")
	}
}
