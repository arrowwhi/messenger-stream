package ws

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/arrowwhi/infrastructure/http/server/middlewares"
	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// Тексты отказов до апгрейда (браузер их не покажет, но их видно в curl и логах прокси).
const (
	msgUnavailable = "Сервис временно недоступен, попробуйте позже."
	msgTooMany     = "Слишком много открытых соединений."
	msgInternal    = "Внутренняя ошибка сервера."
)

// acceptOptions — без сжатия; проверку Origin делает middleware.RequireOrigin
// до апгрейда (с той же логикой, что у REST, включая dev через прокси Vite),
// поэтому встроенная проверка библиотеки выключена.
var acceptOptions = &websocket.AcceptOptions{InsecureSkipVerify: true}

// ServeHTTP обслуживает /ws: сессия из cookie, лимиты, апгрейд, ready,
// команды до закрытия.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.enter() {
		http.Error(w, msgUnavailable, http.StatusServiceUnavailable)
		return
	}
	defer h.wg.Done()

	var token string
	if ck, err := r.Cookie(middleware.SessionCookieName); err == nil {
		token = ck.Value
	}
	p, renewed, err := h.auth.Authenticate(r.Context(), token)
	switch {
	case errors.Is(err, user.ErrUnauthorized):
		// Браузер не видит статус рукопожатия, поэтому отказ — кодом закрытия.
		h.rejectAfterUpgrade(w, r)
		return
	case err != nil:
		// В тексте ошибки нет токена: usecase работает только с его хешем.
		logger.Error(r.Context()).Err(err).Msg("ws authenticate session failed")
		http.Error(w, msgInternal, http.StatusInternalServerError)
		return
	}

	userID := p.User.ID
	if status := h.reserve(slotUser, userID); status != 0 {
		refuse(w, status)
		return
	}
	defer h.release(slotUser, userID)

	if renewed {
		w.Header().Add("Set-Cookie", h.cookies.Session(token))
	}
	ws, err := websocket.Accept(w, r, acceptOptions)
	if err != nil {
		// Accept уже ответил клиенту (400, 426…), запись — в access-логе.
		logger.Debug(r.Context()).Err(err).Msg("ws accept failed")
		return
	}

	c := h.newConn(r, ws)
	c.client = Client{ConnID: c.id, UserID: userID, SessionID: p.Session.ID}
	c.ctx = logger.With(c.ctx, "user_id", userID)
	//nolint:contextcheck // контекст соединения (c.ctx) унаследован от r.Context() в newConn
	h.serveConn(c, func(ctx context.Context) ([]byte, error) {
		calls, ringing, err := h.ready.UserReady(ctx, userID)
		if err != nil {
			return nil, err
		}
		return dto.Encode(dto.TypeReady, converter.ReadyForUser(userID, time.Now(), calls, ringing))
	})
}

// GuestHandler — обработчик /ws/guest: апгрейд, первым кадром guest.auth за
// AuthTimeout, затем как у пользователя, но только команды с AllowGuest.
func (h *Hub) GuestHandler() http.Handler {
	return http.HandlerFunc(h.serveGuest)
}

func (h *Hub) serveGuest(w http.ResponseWriter, r *http.Request) {
	if !h.enter() {
		http.Error(w, msgUnavailable, http.StatusServiceUnavailable)
		return
	}
	defer h.wg.Done()

	if status := h.reserve(slotGuest, 0); status != 0 {
		refuse(w, status)
		return
	}
	authed := false
	defer func() {
		if authed {
			h.release(slotAnon, 0)
		} else {
			h.release(slotGuest, 0)
		}
	}()

	ws, err := websocket.Accept(w, r, acceptOptions)
	if err != nil {
		logger.Debug(r.Context()).Err(err).Msg("ws accept failed")
		return
	}
	c := h.newConn(r, ws)
	c.ctx = logger.With(c.ctx, "guest", true)
	if !h.track(c) {
		h.closeAndDrain(c, websocket.StatusGoingAway, reasonShutdown)
		return
	}

	principal, id, code := h.authenticateGuest(c) //nolint:contextcheck // контекст — c.ctx, от r.Context()
	if code != 0 {
		h.closeAndDrain(c, code, reasonFor(code))
		h.untrack(c)
		return
	}
	h.guestAuthed()
	authed = true

	c.client = Client{ConnID: c.id, Guest: &principal}
	c.ctx = logger.With(c.ctx, "peer_id", string(principal.Peer.ID))
	if id != "" {
		// Ответ на guest.auth с id: ack уйдёт из очереди сразу после ready.
		c.send(dto.TypeAck, dto.AckPayload{ID: id})
	}
	//nolint:contextcheck // контекст соединения (c.ctx) унаследован от r.Context() в newConn
	h.serveConn(c, func(context.Context) ([]byte, error) {
		return dto.Encode(dto.TypeReady, converter.ReadyForGuest(principal.Peer, time.Now(), principal.Call))
	})
}

// authenticateGuest ждёт первый кадр guest.auth не дольше AuthTimeout.
// Возвращает гостя и id команды либо код закрытия: 4408 — не успел (или
// соединение оборвалось раньше), 4401 — иной кадр или неверный токен.
func (h *Hub) authenticateGuest(c *conn) (GuestPrincipal, string, websocket.StatusCode) {
	c.ws.SetReadLimit(h.cfg.MaxFrameBytes)
	timer := time.AfterFunc(h.cfg.AuthTimeout, func() {
		c.closeWith(dto.CloseAuthTimeout, reasonAuthTimeout, h.closeGrace())
	})
	typ, data, err := c.ws.Read(c.ctx)
	if !timer.Stop() || err != nil {
		// Срок вышел (кадр 4408 уже отправлен) или соединение оборвалось.
		return GuestPrincipal{}, "", dto.CloseAuthTimeout
	}

	f, id, err := parseFrame(data)
	if typ != websocket.MessageText || err != nil || f.Type != dto.TypeGuestAuth {
		return GuestPrincipal{}, "", dto.CloseUnauthorized
	}
	p, err := DecodePayload[dto.GuestAuthPayload](f.Payload)
	if err != nil || p.GuestToken == "" {
		return GuestPrincipal{}, "", dto.CloseUnauthorized
	}
	ctx, cancel := context.WithTimeout(c.ctx, h.cfg.CommandTimeout)
	defer cancel()
	principal, err := h.guests.AuthenticateGuest(ctx, p.GuestToken)
	if err != nil {
		if !errors.Is(err, user.ErrUnauthorized) {
			logger.Error(c.ctx).Err(err).Msg("ws authenticate guest failed")
		}
		return GuestPrincipal{}, "", dto.CloseUnauthorized
	}
	return principal, id, 0
}

// guestAuthed переводит гостя из «ждущих guest.auth» в обычные соединения.
func (h *Hub) guestAuthed() {
	h.mu.Lock()
	h.pendingG--
	h.mu.Unlock()
}

// rejectAfterUpgrade — отказ в сессии: апгрейд и сразу закрытие 4401.
func (h *Hub) rejectAfterUpgrade(w http.ResponseWriter, r *http.Request) {
	if status := h.reserve(slotAnon, 0); status != 0 {
		refuse(w, status)
		return
	}
	defer h.release(slotAnon, 0)

	ws, err := websocket.Accept(w, r, acceptOptions)
	if err != nil {
		logger.Debug(r.Context()).Err(err).Msg("ws accept failed")
		return
	}
	c := h.newConn(r, ws)
	if !h.track(c) {
		h.closeAndDrain(c, websocket.StatusGoingAway, reasonShutdown)
		return
	}
	defer h.untrack(c)
	h.closeAndDrain(c, dto.CloseUnauthorized, reasonUnauthorized)
	logger.Debug(r.Context()).Str("remote_addr", r.RemoteAddr).Msg("ws rejected: no session")
}

// closeAndDrain закрывает ещё не зарегистрированное соединение и читает до
// конца рукопожатия (или до принудительного разрыва через CloseGrace).
func (h *Hub) closeAndDrain(c *conn, code websocket.StatusCode, reason string) {
	c.closeWith(code, reason, h.closeGrace())
	for {
		if _, _, err := c.ws.Read(c.ctx); err != nil {
			break
		}
	}
	c.finish()
}

// serveConn регистрирует соединение, пишет ready напрямую в сокет, запускает
// писателя очереди и читает команды до закрытия. События, пришедшие между
// регистрацией и ready, ждут в очереди и не обгоняют ready.
func (h *Hub) serveConn(c *conn, ready func(ctx context.Context) ([]byte, error)) {
	c.ws.SetReadLimit(h.cfg.MaxFrameBytes)
	c.ctx = logger.With(c.ctx, "conn_id", string(c.id))
	if code := h.register(c); code != 0 {
		reason := reasonShutdown
		if code == dto.CloseUnauthorized {
			reason = reasonSession
		}
		h.closeAndDrain(c, code, reason)
		h.untrack(c)
		return
	}

	start := time.Now()
	logger.Info(c.ctx).Msg("ws connected")
	if c.client.Guest == nil {
		for _, fn := range h.connect {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), h.cfg.CommandTimeout)
			fn(ctx, c.client)
			cancel()
		}
	}

	readErr := h.run(c, ready)

	h.unregister(c)
	c.finish()
	for _, fn := range h.disconnect {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), h.cfg.CommandTimeout)
		fn(ctx, c.client)
		cancel()
	}

	code := c.sentCode()
	if code == 0 {
		code = websocket.CloseStatus(readErr)
	}
	logger.Info(c.ctx).
		Int("close_code", int(code)).
		Dur("duration", time.Since(start)).
		Msg("ws disconnected")
}

// run — жизнь зарегистрированного соединения; возвращает ошибку чтения.
func (h *Hub) run(c *conn, ready func(ctx context.Context) ([]byte, error)) error {
	ctx, cancel := context.WithTimeout(c.ctx, h.cfg.CommandTimeout)
	frame, err := ready(ctx)
	cancel()
	if err != nil {
		logger.Error(c.ctx).Err(err).Msg("ws ready failed")
		c.closeWith(websocket.StatusInternalError, reasonInternal, h.closeGrace())
		return h.drain(c)
	}
	if err := c.write(frame); err != nil {
		return err
	}

	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		c.writeLoop()
	}()
	defer func() {
		c.cancel(errDone)
		<-writerDone
	}()
	// Если между регистрацией и стартом писателя что-то пришло, сигнал уже
	// лежит в wake — писатель отправит очередь сразу.

	idle := time.AfterFunc(h.cfg.IdleTimeout, func() {
		c.closeWith(websocket.StatusPolicyViolation, reasonIdle, h.closeGrace())
	})
	defer idle.Stop()

	for {
		typ, data, err := c.ws.Read(c.ctx)
		if err != nil {
			return err
		}
		idle.Reset(h.cfg.IdleTimeout)
		if c.isClosing() {
			continue // дочитываем до ответа на кадр закрытия
		}
		if !c.beginCommand() {
			continue // гость уходит (expel): команды больше не выполняются
		}
		h.dispatch(c, typ, data)
		c.endCommand()
	}
}

// drain читает до закрытия соединения (кадр закрытия уже отправлен).
func (h *Hub) drain(c *conn) error {
	for {
		if _, _, err := c.ws.Read(c.ctx); err != nil {
			return err
		}
	}
}

// connContext — контекст соединения с полями лога запроса. request_id в наш
// логгер сам не попадает — берём его из контекста middleware инфраструктуры.
func connContext(r *http.Request) context.Context {
	ctx := r.Context()
	if id, ok := ctx.Value(middlewares.RequestIDKey).(string); ok && id != "" {
		ctx = logger.With(ctx, "request_id", id)
	}
	return logger.With(ctx, "remote_addr", r.RemoteAddr)
}

// refuse — отказ до апгрейда по лимиту.
func refuse(w http.ResponseWriter, status int) {
	msg := msgUnavailable
	if status == http.StatusTooManyRequests {
		msg = msgTooMany
	}
	http.Error(w, msg, status)
}

// reasonFor — причина закрытия для кода отказа гостю.
func reasonFor(code websocket.StatusCode) string {
	if code == dto.CloseAuthTimeout {
		return reasonAuthTimeout
	}
	return reasonUnauthorized
}
