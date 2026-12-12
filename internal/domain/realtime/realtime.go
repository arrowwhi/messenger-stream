// Package realtime — порт доставки событий в реальном времени (WebSocket).
//
// Сценарии (usecase chat, call, guest) публикуют доменные события через
// Publisher, не зная о транспорте. Реализует порт хаб transport/ws: он
// переводит событие в кадр протокола (ws/converter.Event) и ставит его в
// очереди исходящих нужных соединений.
//
// Доставка — «не более одного раза»: методы не блокируются на медленных
// получателях и не возвращают ошибок. Кадр, который не удалось доставить
// (получатель не в сети, соединение закрылось, переполнилась очередь), просто
// теряется; источник истины — REST (api/PROTOCOL.md, раздел 2).
//
// Только стандартная библиотека.
package realtime

import "context"

// ConnID — непрозрачный идентификатор одного соединения WebSocket (вкладки).
type ConnID string

// Event — доменное событие для рассылки. Конкретные типы объявляют домены
// (chat, call); метод-маркер лишь ограничивает, что можно опубликовать.
type Event interface {
	RealtimeEvent()
}

// Publisher рассылает события подключённым клиентам.
type Publisher interface {
	// ToUser — всем соединениям пользователя.
	ToUser(ctx context.Context, userID int64, e Event)
	// ToUserExcept — всем соединениям пользователя, кроме except (другие
	// вкладки того, кто ответил на вызов: answered_elsewhere,
	// declined_elsewhere).
	ToUserExcept(ctx context.Context, userID int64, except ConnID, e Event)
	// ToUsers — всем соединениям каждого пользователя из списка; кадр
	// кодируется один раз.
	ToUsers(ctx context.Context, userIDs []int64, e Event)
	// ToConn — одному соединению.
	ToConn(ctx context.Context, conn ConnID, e Event)
	// ToConns — перечисленным соединениям; кадр кодируется один раз.
	ToConns(ctx context.Context, conns []ConnID, e Event)
}

// Offerer — необязательное расширение Publisher: доставка, которая
// отказывает, вместо того чтобы переполнить очередь получателя. Нужна там,
// где поток кадров задаёт другой клиент (call.signal): тогда перегрузку
// получает отправитель, а не соединение получателя.
type Offerer interface {
	// OfferConn ставит кадр в очередь соединения, только если в ней остаётся
	// запас для других кадров; false — очередь близка к пределу, кадр не
	// поставлен. Соединения нет или оно закрывается — true (кадр теряется,
	// как в ToConn).
	OfferConn(ctx context.Context, conn ConnID, e Event) bool
}
