package ws

import (
	"context"

	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// Закрытие соединений гостей, чья сессия погасла (порт call.GuestConns
// сигнализации звонков): гость сам вышел из звонка или звонок закончился.
//
// Соединение закрывается кодом 4401, но не сразу, а когда писатель отправит
// всё, что уже стоит в очереди (call.peer.left, call.ended), — closeWith
// очередь сбросил бы. Если в этот момент соединение выполняет команду
// (например, сам call.leave гостя, внутри которого сигнализация и просит
// закрыть соединение), закрытие откладывается до её ответа: ack уходит
// раньше кадра закрытия. После решения закрыть новые кадры в очередь не
// ставятся.

var _ call.GuestConns = (*Hub)(nil)

// CloseGuestPeer закрывает соединение гостя с местом peer (4401) после уже
// поставленных кадров и ответа на текущую команду. Нет такого — ничего.
func (h *Hub) CloseGuestPeer(_ context.Context, peer call.PeerID) {
	h.mu.RLock()
	c := h.byPeer[peer]
	h.mu.RUnlock()
	if c != nil {
		c.expel(dto.CloseUnauthorized)
	}
}

// CloseGuestCall закрывает соединения всех гостей звонка callID (4401) — и
// вошедших в комнату, и ещё не вошедших — после уже поставленных кадров.
func (h *Hub) CloseGuestCall(_ context.Context, callID call.ID) {
	h.mu.RLock()
	var list []*conn
	for _, c := range h.byPeer {
		if c.client.Guest.Call.CallID == callID {
			list = append(list, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range list {
		c.expel(dto.CloseUnauthorized)
	}
}

// expel решает закрыть соединение гостя кодом code (4401 — сессия погасла,
// 4409 — вытеснено) после отправки очереди. Идёт команда — после её ответа
// (endCommand). Побеждает первое решение: повторный вызов и вызов на
// закрывающемся соединении ничего не делают.
func (c *conn) expel(code websocket.StatusCode) {
	c.mu.Lock()
	if c.closing || c.expelling || c.expelPending {
		c.mu.Unlock()
		return
	}
	c.expelCode = code
	if c.inCommand {
		c.expelPending = true
		c.mu.Unlock()
		return
	}
	c.expelling = true
	c.mu.Unlock()
	c.wakeWriter()
}

// beginCommand отмечает начало команды гостя (горутина чтения); false —
// соединение уже решено закрыть, команду не выполнять (иначе гость с
// погасшим токеном мог бы, например, снова войти в комнату, пока уходит его
// очередь). У соединений пользователей отметок нет: их expel не закрывает.
func (c *conn) beginCommand() bool {
	if c.client.Guest == nil {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.expelling {
		return false
	}
	c.inCommand = true
	return true
}

// endCommand — конец команды гостя: ответ уже в очереди; отложенное
// закрытие начинается.
func (c *conn) endCommand() {
	if c.client.Guest == nil {
		return
	}
	c.mu.Lock()
	c.inCommand = false
	start := c.expelPending && !c.closing && !c.expelling
	c.expelPending = false
	if start {
		c.expelling = true
	}
	c.mu.Unlock()
	if start {
		c.wakeWriter()
	}
}

// expelDue — пора закрыть (и каким кодом): решено закрыть, очередь
// отправлена (новые кадры не принимаются, поэтому пустая очередь пустой и
// останется).
func (c *conn) expelDue() (websocket.StatusCode, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.expelCode, c.expelling && !c.closing && len(c.queue) == 0
}

// wakeWriter будит писателя очереди.
func (c *conn) wakeWriter() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}
