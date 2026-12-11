package ws

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
)

// RunSessionCheck раз в SessionCheckInterval сверяет сессии живых соединений
// пользователей с хранилищем (порт SessionChecker) и закрывает кодом 4401
// соединения, чья сессия исчезла или истекла: сброс пароля командой
// администратора (другой процесс, Hub.CloseSession из него не вызвать),
// истечение срока, фоновая чистка. Работает, пока ctx не отменён; без
// Deps.Sessions сразу возвращается.
//
// Ошибка хранилища ничего не закрывает (сбой базы не должен разом отключить
// всех) и только пишется в лог; следующая попытка — через интервал.
func (h *Hub) RunSessionCheck(ctx context.Context) {
	if h.sessions == nil {
		return
	}
	ticker := time.NewTicker(h.cfg.SessionCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		closed, err := h.checkSessions(ctx)
		if err != nil && ctx.Err() == nil {
			logger.Warn(ctx).Err(err).Msg("ws session check failed")
		}
		if closed > 0 {
			logger.Info(ctx).Int("sessions", closed).Msg("ws sessions revoked")
		}
	}
}

// checkSessions — один проход: id сессий зарегистрированных соединений
// пользователей собираются под мьютексом реестра, сверяются пакетами по
// SessionCheckBatch уже без него; сессии, которых нет в ответе, закрываются
// через CloseSession. Возвращает число закрытых сессий. На ошибке пакета
// проход прерывается: сессии этого и следующих пакетов не трогаются.
func (h *Hub) checkSessions(ctx context.Context) (int, error) {
	ids := h.liveSessionIDs()
	closed := 0
	for batch := range slices.Chunk(ids, h.cfg.SessionCheckBatch) {
		qctx, cancel := context.WithTimeout(ctx, h.cfg.SessionCheckTimeout)
		active, err := h.sessions.ActiveSessions(qctx, batch)
		cancel()
		if err != nil {
			return closed, fmt.Errorf("check %d sessions: %w", len(batch), err)
		}
		alive := make(map[int64]struct{}, len(active))
		for _, id := range active {
			alive[id] = struct{}{}
		}
		for _, id := range batch {
			if _, ok := alive[id]; !ok {
				h.CloseSession(id)
				closed++
			}
		}
	}
	return closed, nil
}

// liveSessionIDs — id сессий зарегистрированных соединений пользователей,
// без повторов, по возрастанию (гости сессий не имеют).
func (h *Hub) liveSessionIDs() []int64 {
	h.mu.RLock()
	ids := make([]int64, 0, len(h.conns))
	for _, c := range h.conns {
		if c.client.Guest == nil {
			ids = append(ids, c.client.SessionID)
		}
	}
	h.mu.RUnlock()
	slices.Sort(ids)
	return slices.Compact(ids)
}
