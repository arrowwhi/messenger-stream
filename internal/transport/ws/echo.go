package ws

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/arrowwhi/infrastructure/http/server/middlewares"
	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
)

const (
	// maxMessageSize — предельный размер одного входящего сообщения. Больше —
	// соединение закрывается кодом 1009 (message too big).
	maxMessageSize = 32 << 10

	// DefaultIdleTimeout — сколько эхо ждёт сообщения от клиента, прежде чем
	// закрыть соединение.
	DefaultIdleTimeout = 2 * time.Minute
	// DefaultMaxConns — сколько соединений эхо держит одновременно.
	DefaultMaxConns = 64

	shutdownReason = "server is shutting down"
	idleReason     = "idle timeout"
)

// errShutdownDeadline — причина отмены контекста соединения, когда Shutdown
// не дождался закрытия по рукопожатию.
var errShutdownDeadline = errors.New("ws: shutdown deadline exceeded")

// EchoConfig — ограничения эхо-обработчика; нулевые поля — значения по умолчанию.
type EchoConfig struct {
	// IdleTimeout — простой чтения: если клиент молчит дольше, соединение
	// закрывается кодом 1008 (policy violation).
	IdleTimeout time.Duration
	// MaxConns — предел одновременных соединений; сверх него — 503 до апгрейда.
	MaxConns int
}

// Echo — ВРЕМЕННЫЙ обработчик /ws: возвращает клиенту каждое его сообщение.
// Нужен, чтобы проверить, что WebSocket проходит через HTTP-сервер проекта
// (апгрейд, таймауты, остановка). На этапе 2 PLAN.md его заменит хаб —
// с проверкой сессии, событиями чата, буфером исходящих и пингами.
//
// /ws пока открыт без аутентификации, поэтому эхо ограничено: простой чтения
// (IdleTimeout) и число одновременных соединений (MaxConns). Хаб заменит эти
// ограничения аутентификацией и пингами.
//
// Захваченные (hijacked) соединения http.Server не отслеживает: при остановке
// он их не ждёт и не закрывает. Поэтому Echo сам ведёт учёт соединений, а
// Shutdown регистрируется хуком остановки сервера.
type Echo struct {
	// conns — соединения и отмена их контекстов (Read/Write идут под ним).
	conns       map[*websocket.Conn]context.CancelCauseFunc
	wg          sync.WaitGroup
	idleTimeout time.Duration
	maxConns    int
	active      int // обработчики, принятые до апгрейда (под mu)
	mu          sync.Mutex
	closed      bool
}

// NewEcho создаёт эхо-обработчик.
func NewEcho(cfg EchoConfig) *Echo {
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = DefaultIdleTimeout
	}
	if cfg.MaxConns <= 0 {
		cfg.MaxConns = DefaultMaxConns
	}

	return &Echo{
		conns:       make(map[*websocket.Conn]context.CancelCauseFunc),
		idleTimeout: cfg.IdleTimeout,
		maxConns:    cfg.MaxConns,
	}
}

// ServeHTTP принимает WebSocket и отвечает эхом до закрытия соединения.
func (e *Echo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if status, msg := e.admit(); status != 0 {
		http.Error(w, msg, status)
		return
	}
	defer e.release()

	// Сжатие выключено (по умолчанию), Origin проверяется библиотекой:
	// он должен совпадать с Host запроса.
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		// Accept уже ответил клиенту ошибкой (426, 403…), её пишет access-лог.
		logger.Debug(r.Context()).Err(err).Str("remote_addr", r.RemoteAddr).Msg("ws accept failed")
		return
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(maxMessageSize)

	// Контекст соединения: его отмена сразу рвёт соединение (библиотека
	// закрывает сокет при отмене контекста идущего Read/Write).
	ctx, cancel := context.WithCancelCause(r.Context())
	defer cancel(nil)

	if !e.track(c, cancel) {
		_ = c.Close(websocket.StatusGoingAway, shutdownReason)
		return
	}
	defer e.untrack(c)

	// Access-лог пишет запись о /ws только при закрытии соединения,
	// поэтому о подключении пишем сами. request_id в наш логгер сам не
	// попадает — берём его из контекста middleware инфраструктуры.
	if id, ok := ctx.Value(middlewares.RequestIDKey).(string); ok && id != "" {
		ctx = logger.With(ctx, "request_id", id)
	}
	ctx = logger.With(ctx, "remote_addr", r.RemoteAddr)

	start := time.Now()
	logger.Info(ctx).Msg("ws connected")

	err = e.echo(ctx, c)

	logger.Info(ctx).
		Int("close_code", int(websocket.CloseStatus(err))).
		Dur("duration", time.Since(start)).
		Msg("ws disconnected")
}

// admit решает до апгрейда, принимать ли соединение. Счётчик и wg меняются
// под тем же мьютексом, что и проверка closed: Shutdown либо дождётся
// обработчика, либо обработчик увидит closed.
func (e *Echo) admit() (status int, msg string) {
	e.mu.Lock()
	defer e.mu.Unlock()

	switch {
	case e.closed:
		return http.StatusServiceUnavailable, "Сервис останавливается"
	case e.active >= e.maxConns:
		return http.StatusServiceUnavailable, "Слишком много соединений, попробуйте позже"
	}
	e.active++
	e.wg.Add(1)

	return 0, ""
}

func (e *Echo) release() {
	e.mu.Lock()
	e.active--
	e.mu.Unlock()
	e.wg.Done()
}

// echo читает сообщения и отправляет их обратно, пока соединение живо.
// Если клиент молчит дольше idleTimeout, соединение закрывается кодом 1008.
// Возвращает ошибку, которой закончилось чтение или запись.
func (e *Echo) echo(ctx context.Context, c *websocket.Conn) error {
	// Close ждёт ответного кадра клиента, поэтому вызывается из таймера,
	// а не из этого цикла: Read тем временем примет ответ и вернёт CloseError.
	idle := time.AfterFunc(e.idleTimeout, func() {
		_ = c.Close(websocket.StatusPolicyViolation, idleReason)
	})
	defer idle.Stop()

	for {
		typ, data, err := c.Read(ctx)
		if err != nil {
			return err
		}
		idle.Reset(e.idleTimeout)
		if err := c.Write(ctx, typ, data); err != nil {
			return err
		}
	}
}

func (e *Echo) track(c *websocket.Conn, cancel context.CancelCauseFunc) bool {
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed {
		return false
	}
	e.conns[c] = cancel

	return true
}

func (e *Echo) untrack(c *websocket.Conn) {
	e.mu.Lock()
	delete(e.conns, c)
	e.mu.Unlock()
}

// Shutdown закрывает все соединения кодом 1001 (going away) и ждёт, пока
// завершатся обработчики, но не дольше ctx. Новые подключения после вызова
// отклоняются.
//
// Если ctx истёк раньше, Shutdown отменяет контексты соединений — библиотека
// сразу закрывает их сокеты, обработчики выходят — и возвращает ошибку, не
// дожидаясь их. CloseNow здесь не годится: пока идёт Close, он ждёт его
// завершения (до 5 с на запись кадра и ещё до 5 с на ответ клиента).
func (e *Echo) Shutdown(ctx context.Context) error {
	e.mu.Lock()
	e.closed = true
	conns := make(map[*websocket.Conn]context.CancelCauseFunc, len(e.conns))
	for c, cancel := range e.conns {
		conns[c] = cancel
	}
	e.mu.Unlock()

	// Close блокируется до ответа клиента — закрываем параллельно и не ждём:
	// эти горутины завершатся сами, когда соединение закроется.
	for c := range conns {
		go func() { _ = c.Close(websocket.StatusGoingAway, shutdownReason) }()
	}

	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		for _, cancel := range conns {
			cancel(errShutdownDeadline)
		}
		return fmt.Errorf("ws: %d connection(s) did not close in time: %w", len(conns), ctx.Err())
	}
}
