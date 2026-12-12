package chat

import "context"

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -source=ports.go -destination=mocks/roster.go -package=mocks

// CallRoster — состав звонков, нужный сценариям переписки: после того как
// участника удалили из группы или он вышел, его выводят из звонка этой группы.
//
// Реализует usecase/call.Signaling.RemoveUser: выводит из комнаты и
// публикует итог (call.peer.left, call.summary, при закрытии — call.ended и
// call_ended в чат). Без Deps.Calls — заглушка noCalls. Вызывается после
// фиксации транзакции и ошибок не возвращает: доставка событий звонка — «не
// более одного раза».
type CallRoster interface {
	RemoveUser(ctx context.Context, chatID, userID int64)
}

// noCalls — CallRoster без звонков.
type noCalls struct{}

func (noCalls) RemoveUser(context.Context, int64, int64) {}

// PresenceNotifier — сервис присутствия (usecase presence): после того как
// изменился круг видимости пользователей (первое сообщение в личном чате,
// создание группы, добавление или удаление участника, выход), каждому из них
// нужен свежий снимок присутствия. Вызывается после фиксации транзакции,
// ошибок не возвращает и не блокируется на базе.
type PresenceNotifier interface {
	ContactsChanged(ctx context.Context, userIDs []int64)
}

// noPresence — PresenceNotifier без присутствия.
type noPresence struct{}

func (noPresence) ContactsChanged(context.Context, []int64) {}
