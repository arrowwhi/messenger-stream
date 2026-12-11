package presence

import (
	"context"
	"time"
)

// Contacts — круг видимости пользователя.
type Contacts interface {
	// Contacts — соседи userID по чатам: участники его групп и собеседники по
	// личным чатам, в которых есть сообщения; без него самого, без повторов,
	// порядок не задан.
	Contacts(ctx context.Context, userID int64) ([]Contact, error)
}

// LastSeenStore — запись last_seen_at.
type LastSeenStore interface {
	// SetLastSeen записывает at всем перечисленным пользователям; более
	// позднее уже записанное значение не затирается.
	SetLastSeen(ctx context.Context, userIDs []int64, at time.Time) error
}
