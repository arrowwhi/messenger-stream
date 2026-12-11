package field_test

import (
	"errors"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
)

func TestLength(t *testing.T) {
	tests := []struct {
		in       string
		min, max int
		want     error
	}{
		{"", 1, 5, field.ErrRequired},
		{"ab", 3, 5, field.ErrTooShort},
		{"абв", 3, 5, nil},
		{"абвгд", 3, 5, nil},
		{"абвгде", 3, 5, field.ErrTooLong},
		{"🔥🔥", 1, 2, nil},
	}
	for _, tt := range tests {
		if got := field.Length(tt.in, tt.min, tt.max); !errors.Is(got, tt.want) {
			t.Errorf("Length(%q, %d, %d) = %v, want %v", tt.in, tt.min, tt.max, got, tt.want)
		}
	}
}
