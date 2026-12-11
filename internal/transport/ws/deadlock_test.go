package ws

import (
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// Регрессия: рассылка в соединение с переполненной очередью не должна
// держать мьютекс реестра, пока закрывает это соединение. Раньше sendUsers
// держал h.mu.RLock, enqueue при переполнении снова брал h.mu.RLock
// (closeGrace), и ожидающий h.mu.Lock между ними вешал хаб навсегда.
//
// Порядок событий задан явно: тест держит мьютекс медленного соединения,
// рассылка встаёт на нём, затем появляется ожидающий писатель реестра, и
// только потом мьютекс соединения отпускается — очередь переполнена.
func TestHub_OverflowDuringPendingRegistryLockDoesNotDeadlock(t *testing.T) {
	ctx := testCtx(t)
	env := startHub(t, HubConfig{QueueFrames: 4}, Deps{})
	c := env.connectUser(ctx, t, "slow", 2, 20)
	slow := env.hub.lookup(env.hub.connIDs(2)[0])

	// Очередь «полна», а писатель не разбужен (wake не сигналим).
	slow.mu.Lock()
	for range 4 {
		slow.queue = append(slow.queue, []byte("x"))
	}
	slow.queued = 4

	frame, err := dto.Encode(dto.TypePong, dto.EmptyPayload{})
	if err != nil {
		t.Fatal(err)
	}
	sent := make(chan struct{})
	go func() {
		env.hub.sendUsers([]int64{2}, frame)
		close(sent)
	}()
	time.Sleep(50 * time.Millisecond) // рассылка ждёт slow.mu

	locked := make(chan struct{})
	go func() {
		// Параллельное подключение: допуск берёт h.mu.Lock.
		if env.hub.reserve(slotAnon, 0) == 0 {
			env.hub.release(slotAnon, 0)
		}
		close(locked)
	}()
	time.Sleep(50 * time.Millisecond) // писатель реестра ждёт (или уже прошёл)
	slow.mu.Unlock()

	for name, ch := range map[string]chan struct{}{"sendUsers": sent, "registry Lock": locked} {
		select {
		case <-ch:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s is stuck: hub deadlock", name)
		}
	}
	expectClose(ctx, t, c, websocket.StatusPolicyViolation)
}
