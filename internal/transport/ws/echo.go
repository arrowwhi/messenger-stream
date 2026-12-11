package ws

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/arrowwhi/infrastructure/http/server/middlewares"
	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
)

// maxMessageSize — предельный размер одного входящего сообщения. Больше —
// соединение закрывается кодом 1009 (message too big).
const maxMessageSize = 32 << 10

// shutdownReason — причина в кадре закрытия при остановке сервиса.
const shutdownReason = "server is shutting down"

// Echo — ВРЕМЕННЫЙ обработчик /ws: возвращает клиенту каждое его сообщение.
// Нужен, чтобы проверить, что WebSocket проходит через HTTP-сервер проекта
// (апгрейд, таймауты, остановка). На этапе 2 PLAN.md его заменит хаб —
// с проверкой сессии, событиями чата и буфером исходящих.
//
// Захваченные (hijacked) соединения http.Server не отслеживает: при остановке
// он их не ждёт и не закрывает. Поэтому Echo сам ведёт учёт соединений, а
// Shutdown регистрируется хуком остановки сервера.
type Echo struct {
	conns  map[*websocket.Conn]struct{}
	wg     sync.WaitGroup
	mu     sync.Mutex
	closed bool
}

// NewEcho создаёт эхо-обработчик.
func NewEcho() *Echo {
	return &Echo{conns: make(map[*websocket.Conn]struct{})}
}

// ServeHTTP принимает WebSocket и отвечает эхом до закрытия соединения.
func (e *Echo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// wg.Add под тем же мьютексом, что и проверка closed: Shutdown либо
	// дождётся этого обработчика, либо обработчик увидит closed.
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		http.Error(w, "Сервис останавливается", http.StatusServiceUnavailable)
		return
	}
	e.wg.Add(1)
	e.mu.Unlock()
	defer e.wg.Done()

	// Сжатие выключено (по умолчанию), Origin проверяется библиотекой:
	// он должен совпадать с Host запроса.
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		// Accept уже ответил клиенту ошибкой; access-лог её запишет.
		logger.Warn(r.Context()).Err(err).Str("remote_addr", r.RemoteAddr).Msg("ws accept failed")
		return
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(maxMessageSize)

	if !e.track(c) {
		_ = c.Close(websocket.StatusGoingAway, shutdownReason)
		return
	}
	defer e.untrack(c)

	// Access-лог пишет запись о /ws только при закрытии соединения,
	// поэтому о подключении пишем сами. request_id в наш логгер сам не
	// попадает — берём его из контекста middleware инфраструктуры.
	ctx := r.Context()
	if id, ok := ctx.Value(middlewares.RequestIDKey).(string); ok && id != "" {
		ctx = logger.With(ctx, "request_id", id)
	}
	ctx = logger.With(ctx, "remote_addr", r.RemoteAddr)

	start := time.Now()
	logger.Info(ctx).Msg("ws connected")

	err = echo(ctx, c)

	logger.Info(ctx).
		Int("close_code", int(websocket.CloseStatus(err))).
		Dur("duration", time.Since(start)).
		Msg("ws disconnected")
}

// echo читает сообщения и отправляет их обратно, пока соединение живо.
// Возвращает ошибку, которой закончилось чтение или запись.
func echo(ctx context.Context, c *websocket.Conn) error {
	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return err
		}
		if err := c.Write(ctx, typ, data); err != nil {
			return err
		}
	}
}

func (e *Echo) track(c *websocket.Conn) bool {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed {
		return false
	}
	e.conns[c] = struct{}{}

	return true
}

func (e *Echo) untrack(c *websocket.Conn) {
	e.mu.Lock()
	delete(e.conns, c)
	e.mu.Unlock()
}

// Shutdown закрывает все соединения кодом 1001 (going away) и ждёт, пока
// завершатся обработчики, но не дольше ctx. Новые подключения после вызова
// отклоняются. Повторный вызов только ждёт обработчики.
func (e *Echo) Shutdown(ctx context.Context) error {
	e.mu.Lock()
	e.closed = true
	conns := make([]*websocket.Conn, 0, len(e.conns))
	for c := range e.conns {
		conns = append(conns, c)
	}
	e.mu.Unlock()

	// Close ждёт ответного кадра закрытия от клиента — закрываем параллельно,
	// чтобы один медленный клиент не задерживал остальных.
	var closing sync.WaitGroup
	for _, c := range conns {
		closing.Go(func() { _ = c.Close(websocket.StatusGoingAway, shutdownReason) })
	}

	done := make(chan struct{})
	go func() {
		closing.Wait()
		e.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		// Обработчики не успели: обрываем соединения без рукопожатия.
		for _, c := range conns {
			_ = c.CloseNow()
		}
		return errors.Join(errors.New("ws: connections did not close in time"), ctx.Err())
	}
}
