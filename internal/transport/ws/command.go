package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// maxRequestIDLen — предел длины id команды (RequestId в protocol.yaml).
const maxRequestIDLen = 64

// Client — кто прислал команду: соединение и его владелец.
type Client struct {
	ConnID    realtime.ConnID
	UserID    int64
	SessionID int64
	// Guest != nil — гость (UserID и SessionID нулевые).
	Guest *GuestPrincipal
}

// Ack — успешный ответ на команду. CallID — для call.invite и call.join.
type Ack struct {
	CallID *dto.UUID
}

// HandlerFunc — обработчик команды клиента. Команды одного соединения
// выполняются строго по порядку в его горутине чтения; ctx ограничен
// HubConfig.CommandTimeout. Ошибку хаб переводит в error {code, message}
// через converter.ErrorCode; на команду с id после успеха шлёт ack.
type HandlerFunc func(ctx context.Context, c Client, payload json.RawMessage) (Ack, error)

// DecodePayload строго разбирает нагрузку команды: неизвестные поля и мусор
// после объекта — ошибка, обёрнутая в converter.ErrBadRequest (→ bad_request).
// Обязательность полей и диапазоны проверяет обработчик.
func DecodePayload[T any](raw json.RawMessage) (T, error) {
	var v T
	if err := decodeStrict(raw, &v); err != nil {
		return v, fmt.Errorf("%w: payload: %w", converter.ErrBadRequest, err)
	}
	return v, nil
}

// decodeStrict разбирает ровно одно JSON-значение без неизвестных полей.
func decodeStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after JSON value")
	}
	return nil
}

// inFrame — конверт команды клиента; ID — указатель, чтобы отличить пустую
// строку от отсутствия.
type inFrame struct {
	Type    dto.Type        `json:"type"`
	ID      *string         `json:"id"`
	Payload json.RawMessage `json:"payload"`
}

// parseFrame разбирает конверт по схеме ClientMessage: только поля type, id,
// payload; type не пуст; id 1–64 символа; payload — объект. Возвращает id
// команды, если его можно вернуть клиенту (валиден), даже при ошибке.
func parseFrame(data []byte) (f inFrame, id string, err error) {
	if err := decodeStrict(data, &f); err != nil {
		return f, "", fmt.Errorf("envelope: %w", err)
	}
	if f.ID != nil {
		if n := utf8.RuneCountInString(*f.ID); n < 1 || n > maxRequestIDLen {
			return f, "", errors.New("envelope: invalid id")
		}
		id = *f.ID
	}
	if f.Type == "" {
		return f, id, errors.New("envelope: empty type")
	}
	if p := bytes.TrimLeft(f.Payload, " \t\r\n"); len(p) == 0 || p[0] != '{' {
		return f, id, errors.New("envelope: payload is not an object")
	}
	return f, id, nil
}

// dispatch обрабатывает один кадр клиента: лимит частоты, разбор, права,
// обработчик, ack или error. Соединение из-за кривого кадра не закрывается.
//
// Лимит частоты — общий token bucket соединения; команда,
// зарегистрированная с OwnRateLimit (call.signal), расходует только свой
// bucket. Отказы обоих считаются вместе (StrikeLimit → 4429).
func (h *Hub) dispatch(c *conn, typ websocket.MessageType, data []byte) {
	now := time.Now()
	var (
		f   inFrame
		id  string
		err = errBinaryFrame
	)
	if typ == websocket.MessageText {
		f, id, err = parseFrame(data)
	}
	entry, known := h.handlers[f.Type]
	bucket := &c.bucket
	if err == nil && known && entry.rate > 0 {
		bucket = c.ownBucket(f.Type, entry)
	}
	if !bucket.allow(now) {
		if c.strikes.add(now) {
			c.closeWith(dto.CloseRateLimited, reasonRateLimited, h.closeGrace())
			return
		}
		c.sendError(id, dto.ErrRateLimited)
		return
	}
	if err != nil || !known {
		c.sendError(id, dto.ErrBadRequest)
		return
	}
	if c.client.Guest != nil && !entry.allowGuest {
		c.sendError(id, dto.ErrForbidden)
		return
	}

	ctx, cancel := context.WithTimeout(c.ctx, h.cfg.CommandTimeout)
	ack, err := entry.fn(ctx, c.client, f.Payload)
	cancel()
	if err != nil {
		code := converter.ErrorCode(err)
		if code == dto.ErrInternal {
			logger.Error(c.ctx).Err(err).Str("type", string(f.Type)).Msg("ws command failed")
		}
		c.sendError(id, code)
		return
	}
	if id != "" {
		c.send(dto.TypeAck, dto.AckPayload{ID: id, CallID: ack.CallID})
	}
}

// errBinaryFrame — бинарный кадр: протокол только текстовый.
var errBinaryFrame = errors.New("binary frame")

// ownBucket — свой bucket команды t (заводится при первом использовании);
// вызывается только из горутины чтения.
func (c *conn) ownBucket(t dto.Type, e handlerEntry) *tokenBucket {
	if b, ok := c.buckets[t]; ok {
		return b
	}
	if c.buckets == nil {
		c.buckets = make(map[dto.Type]*tokenBucket)
	}
	b := newTokenBucket(e.rate, e.burst)
	c.buckets[t] = &b
	return &b
}

// handlePing — встроенная команда ping: ответ pong (и ack, если есть id).
func (h *Hub) handlePing(_ context.Context, c Client, raw json.RawMessage) (Ack, error) {
	if _, err := DecodePayload[dto.EmptyPayload](raw); err != nil {
		return Ack{}, err
	}
	if conn := h.lookup(c.ConnID); conn != nil {
		conn.enqueue(h.pongFrame)
	}
	return Ack{}, nil
}
