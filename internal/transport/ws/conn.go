package ws

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// Причины отмены контекста соединения.
var (
	errForced = errors.New("ws: close handshake timed out")
	errDone   = errors.New("ws: connection finished")
)

// conn — одно соединение WebSocket.
//
// Горутины: обработчик HTTP читает кадры и выполняет команды по порядку;
// писатель (writeLoop) — единственный, кто пишет кадры данных в сокет после
// ready. Кадр закрытия пишет отдельная короткоживущая горутина closeWith —
// библиотека разрешает Close параллельно с Read и Write.
//
// Отмена ctx рвёт соединение: библиотека закрывает сокет, когда отменяется
// контекст идущего Read или Write. Поэтому всё, что должно разорвать
// соединение без рукопожатия, отменяет ctx.
type conn struct {
	id     realtime.ConnID
	hub    *Hub
	ws     *websocket.Conn
	ctx    context.Context
	cancel context.CancelCauseFunc
	// client заполняется до регистрации в реестре и дальше не меняется.
	client Client

	wake chan struct{} // писателю: в очереди что-то появилось

	mu        sync.Mutex
	queue     [][]byte
	queued    int // байт в очереди
	closing   bool
	closeCode websocket.StatusCode
	force     *time.Timer // принудительный разрыв после рукопожатия
	// Закрытие гостя после отправки очереди (guest_close.go): inCommand —
	// идёт команда; expelPending — закрыть после её ответа; expelling —
	// новые кадры не ставятся, писатель закроет соединение кодом expelCode
	// (4401 или 4409), отправив очередь.
	inCommand    bool
	expelPending bool
	expelling    bool
	expelCode    websocket.StatusCode

	// Только для горутины чтения.
	bucket  tokenBucket
	strikes strikeWindow
	typing  map[int64]time.Time // чат → когда рассылали typing
	// buckets — свои лимиты частоты команд с OwnRateLimit (call.signal);
	// заводятся при первой такой команде.
	buckets map[dto.Type]*tokenBucket
}

// newConn создаёт соединение; его контекст наследует контекст запроса и поля
// лога request_id и remote_addr.
func (h *Hub) newConn(r *http.Request, ws *websocket.Conn) *conn {
	ctx, cancel := context.WithCancelCause(connContext(r))
	return &conn{
		id:      h.newConnID(),
		hub:     h,
		ws:      ws,
		ctx:     ctx,
		cancel:  cancel,
		wake:    make(chan struct{}, 1),
		bucket:  newTokenBucket(h.cfg.RateLimit, h.cfg.RateBurst),
		strikes: newStrikeWindow(h.cfg.StrikeLimit, h.cfg.StrikeWindow),
	}
}

// enqueue ставит кадр в очередь исходящих, не блокируясь. Переполнение
// (QueueFrames кадров или QueueBytes байт) закрывает только это соединение
// кодом 1008. Одиночный кадр больше QueueBytes в пустую очередь проходит —
// иначе его нельзя было бы отправить вовсе.
func (c *conn) enqueue(frame []byte) {
	c.mu.Lock()
	if c.closing || c.expelling {
		c.mu.Unlock()
		return
	}
	cfg := &c.hub.cfg
	if len(c.queue) >= cfg.QueueFrames || (len(c.queue) > 0 && c.queued+len(frame) > cfg.QueueBytes) {
		c.mu.Unlock()
		c.closeWith(websocket.StatusPolicyViolation, reasonOverflow, c.hub.closeGrace())
		return
	}
	c.queue = append(c.queue, frame)
	c.queued += len(frame)
	c.mu.Unlock()

	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// offer ставит кадр в очередь, только если после этого в ней остаётся
// запас — четверть QueueFrames и QueueBytes — для других кадров; иначе
// false. Как и в enqueue, одиночный кадр в пустую очередь проходит всегда.
// Закрывающееся соединение — true (кадр теряется).
func (c *conn) offer(frame []byte) bool {
	c.mu.Lock()
	if c.closing || c.expelling {
		c.mu.Unlock()
		return true
	}
	cfg := &c.hub.cfg
	maxFrames, maxBytes := cfg.QueueFrames-cfg.QueueFrames/4, cfg.QueueBytes-cfg.QueueBytes/4
	if len(c.queue) >= maxFrames || (len(c.queue) > 0 && c.queued+len(frame) > maxBytes) {
		c.mu.Unlock()
		return false
	}
	c.queue = append(c.queue, frame)
	c.queued += len(frame)
	c.mu.Unlock()

	select {
	case c.wake <- struct{}{}:
	default:
	}
	return true
}

// queueLen — сколько кадров ждут отправки.
func (c *conn) queueLen() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.queue)
}

// send кодирует кадр и ставит его в очередь.
func (c *conn) send(t dto.Type, payload any) {
	frame, err := dto.Encode(t, payload)
	if err != nil {
		logger.Error(c.ctx).Err(err).Str("type", string(t)).Msg("ws encode frame failed")
		return
	}
	c.enqueue(frame)
}

// sendError — кадр error с id команды (пустой — без id).
func (c *conn) sendError(id string, code dto.ErrorCode) {
	c.send(dto.TypeError, dto.ErrorPayload{ID: id, Code: code, Message: converter.ErrorMessage(code)})
}

// next забирает первый кадр очереди; nil — очередь пуста или соединение
// закрывается.
func (c *conn) next() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closing || len(c.queue) == 0 {
		return nil
	}
	frame := c.queue[0]
	c.queue[0] = nil
	c.queue = c.queue[1:]
	c.queued -= len(frame)
	if len(c.queue) == 0 {
		c.queue = nil // отпускаем массив: простаивающее соединение не держит память
	}
	return frame
}

// writeLoop — писатель очереди. Выходит, когда соединение закрывается или
// запись не удалась (тогда рвёт соединение).
func (c *conn) writeLoop() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.wake:
		}
		for frame := c.next(); frame != nil; frame = c.next() {
			if err := c.write(frame); err != nil {
				c.cancel(err)
				return
			}
		}
		if code, due := c.expelDue(); due {
			reason := reasonGuestGone
			if code == dto.CloseReplaced {
				reason = reasonReplaced
			}
			c.closeWith(code, reason, c.hub.closeGrace())
			return
		}
	}
}

// write пишет кадр в сокет с таймаутом WriteTimeout. Истёк таймаут —
// библиотека закрывает соединение.
func (c *conn) write(frame []byte) error {
	ctx, cancel := context.WithTimeout(c.ctx, c.hub.cfg.WriteTimeout)
	defer cancel()
	return c.ws.Write(ctx, websocket.MessageText, frame)
}

// closeWith начинает закрытие: очередь сбрасывается, новые кадры не
// принимаются, кадр закрытия пишется в отдельной горутине. Если клиент не
// завершил рукопожатие за grace, контекст соединения отменяется — сокет
// рвётся, обработчик выходит. Повторный вызов ничего не делает.
func (c *conn) closeWith(code websocket.StatusCode, reason string, grace time.Duration) {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return
	}
	c.closing = true
	c.closeCode = code
	c.queue, c.queued = nil, 0
	c.force = time.AfterFunc(grace, func() { c.cancel(errForced) })
	c.mu.Unlock()

	go func() { _ = c.ws.Close(code, reason) }()
}

// isClosing сообщает, что закрытие уже начато.
func (c *conn) isClosing() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closing
}

// finish освобождает ресурсы соединения после выхода из цикла чтения:
// останавливает таймер разрыва и отменяет контекст (писатель выходит).
// Если закрытие начал сервер, сокет закроет горутина closeWith (её ожидание
// ограничено таймаутами библиотеки), обработчик её не ждёт; иначе сокет
// закрывается сразу.
func (c *conn) finish() {
	c.mu.Lock()
	initiated := c.closing
	c.closing = true
	c.queue, c.queued = nil, 0
	if c.force != nil {
		c.force.Stop()
	}
	c.mu.Unlock()
	c.cancel(errDone)
	if !initiated {
		_ = c.ws.CloseNow()
	}
}

// sentCode — код закрытия, который отправил сервер (0 — не отправлял).
func (c *conn) sentCode() websocket.StatusCode {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closing {
		return 0
	}
	return c.closeCode
}
