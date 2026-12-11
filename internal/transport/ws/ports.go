package ws

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// Порты хаба объявлены здесь, на стороне потребителя. Пока сценарии звонков и
// гостей не готовы, вместо них работают заглушки (nil в Deps).
//
// Моки для тестов пакета — в mock_ports_test.go (тот же пакет, поэтому без
// цикла импортов).

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -source=ports.go -destination=mock_ports_test.go -package=ws

// Authenticator проверяет токен сессии из cookie (usecase auth.Service; та же
// сигнатура, что у middleware.Authenticator). Нет или истекла сессия —
// user.ErrUnauthorized; renewed — сессию продлили, cookie выставить заново.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (p auth.Principal, renewed bool, err error)
}

// GuestPrincipal — гость, предъявивший действующий токен: его место в
// комнате и сводка его звонка (для ready). Сам токен хаб не хранит.
type GuestPrincipal struct {
	Peer call.Peer
	Call call.Summary
}

// GuestAuthenticator проверяет гостевой токен из guest.auth. Неверный или
// погасший токен — user.ErrUnauthorized; любая ошибка закрывает соединение
// кодом 4401, незнакомая ещё и пишется в лог.
type GuestAuthenticator interface {
	AuthenticateGuest(ctx context.Context, token string) (GuestPrincipal, error)
}

// ReadyProvider отдаёт содержимое ready пользователя: идущие звонки в его
// чатах и звонящие ему вызовы.
type ReadyProvider interface {
	UserReady(ctx context.Context, userID int64) (calls []call.Summary, ringing []dto.CallRingPayload, err error)
}

// MemberStore — участники чата для typing (подмножество chat.MemberStore).
// IDs — id участников; нет чата — chat.ErrChatNotFound.
type MemberStore interface {
	IDs(ctx context.Context, chatID int64) ([]int64, error)
}

// SessionChecker сверяет сессии живых соединений (usecase auth.Service):
// возвращает те из ids, сессии которых есть и не истекли, порядок не задан.
type SessionChecker interface {
	ActiveSessions(ctx context.Context, ids []int64) ([]int64, error)
}

// noGuests — заглушка до этапа гостей: любой токен недействителен.
type noGuests struct{}

func (noGuests) AuthenticateGuest(context.Context, string) (GuestPrincipal, error) {
	return GuestPrincipal{}, user.ErrUnauthorized
}

// noReady — заглушка до этапа звонков: ни звонков, ни вызовов.
type noReady struct{}

func (noReady) UserReady(context.Context, int64) ([]call.Summary, []dto.CallRingPayload, error) {
	return nil, nil, nil
}
