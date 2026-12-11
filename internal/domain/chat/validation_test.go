package chat_test

import (
	"errors"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
)

func TestFields(t *testing.T) {
	if err := chat.Fields(map[string]error{"title": nil}); err != nil {
		t.Errorf("Fields without errors = %v, want nil", err)
	}
	err := chat.Fields(map[string]error{"user_ids": field.ErrNotFound, "title": nil})
	var ve *chat.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 || !errors.Is(ve.Fields["user_ids"], field.ErrNotFound) {
		t.Fatalf("Fields = %#v", err)
	}
	if got, want := err.Error(), "validation failed: user_ids: referenced object not found"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if err := chat.FieldError("user_id", field.ErrSelf); !errors.As(err, &ve) || !errors.Is(ve.Fields["user_id"], field.ErrSelf) {
		t.Errorf("FieldError = %#v", err)
	}
}

// События переписки публикуются через realtime.Publisher.
var _ = []realtime.Event{
	chat.MessageNew{},
	chat.MessageReaction{},
	chat.ChatRead{},
	chat.ChatCreated{},
	chat.ChatUpdated{},
	chat.ChatRemoved{},
}
