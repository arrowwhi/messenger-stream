package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// maxTypingChats — сколько чатов помнит троттлинг typing одного соединения,
// прежде чем выбросить устаревшие записи.
const maxTypingChats = 16

// handleTyping — команда typing {chat_id}: chat.typing {chat_id, user_id}
// всем участникам чата, кроме автора (и всех его соединений). Один вызов
// MemberStore.IDs даёт и проверку участия, и получателей. Не участник —
// forbidden, нет чата — not_found. Повтор в тот же чат с того же соединения
// чаще TypingInterval — ack без рассылки.
func (h *Hub) handleTyping(ctx context.Context, c Client, raw json.RawMessage) (Ack, error) {
	p, err := DecodePayload[dto.ChatIDPayload](raw)
	if err != nil {
		return Ack{}, err
	}
	if p.ChatID < 1 {
		return Ack{}, fmt.Errorf("%w: chat_id must be positive", converter.ErrBadRequest)
	}
	conn := h.lookup(c.ConnID)
	if conn == nil {
		return Ack{}, nil
	}
	now := time.Now()
	if last, ok := conn.typing[p.ChatID]; ok && now.Sub(last) < h.cfg.TypingInterval {
		return Ack{}, nil
	}

	ids, err := h.members.IDs(ctx, p.ChatID)
	if err != nil {
		return Ack{}, fmt.Errorf("typing: %w", err)
	}
	if !slices.Contains(ids, c.UserID) {
		return Ack{}, chat.ErrNotMember
	}
	conn.rememberTyping(p.ChatID, now, h.cfg.TypingInterval)

	recipients := slices.DeleteFunc(ids, func(id int64) bool { return id == c.UserID })
	if len(recipients) == 0 {
		return Ack{}, nil
	}
	frame, err := dto.Encode(dto.TypeChatTyping, dto.ChatTypingPayload{ChatID: p.ChatID, UserID: c.UserID})
	if err != nil {
		return Ack{}, err
	}
	h.sendUsers(recipients, frame)
	return Ack{}, nil
}

// rememberTyping отмечает рассылку typing в чат; вызывается только из
// горутины чтения соединения.
func (c *conn) rememberTyping(chatID int64, now time.Time, interval time.Duration) {
	if c.typing == nil {
		c.typing = make(map[int64]time.Time)
	}
	if len(c.typing) >= maxTypingChats {
		for id, at := range c.typing {
			if now.Sub(at) >= interval {
				delete(c.typing, id)
			}
		}
	}
	c.typing[chatID] = now
}
