package memory

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
)

// fillCalls заводит n групповых звонков по 5 участников; withChat — плюс
// полный чат: ChatHistorySize сообщений по ChatTextMaxLen кириллических
// символов (2 байта в UTF-8 каждый).
func fillCalls(tb testing.TB, s *CallStore, n int, withChat bool) {
	tb.Helper()
	text := strings.Repeat("я", call.ChatTextMaxLen)
	for c := range n {
		chatID := int64(c + 1)
		var first call.ConnID
		for u := range call.Capacity {
			conn := fmt.Sprintf("c%d-%d", c, u)
			_, err := s.Join(call.JoinInput{
				ChatID: chatID, Kind: call.KindGroup, Title: "Друзья",
				Peer: call.Peer{
					ID: call.PeerID(fmt.Sprintf("peer-%022d", c*call.Capacity+u)), UserID: int64(c*call.Capacity + u + 1),
					Name: "Участник Звонка", ConnID: call.ConnID(conn), MicAvailable: true,
				},
				Now: t0, NewCallID: call.ID{byte(c), byte(c >> 8), byte(c >> 16)},
			})
			if err != nil {
				tb.Fatal(err)
			}
			if u == 0 {
				first = call.ConnID(conn)
			}
		}
		if !withChat {
			continue
		}
		for i := range call.ChatHistorySize {
			// Как из сети: у каждого сообщения своя строка, а не общая.
			msg := strings.Clone(text)
			if _, err := s.AppendChat(first, call.ID{byte(c), byte(c >> 8), byte(c >> 16)}, call.ClientID{byte(i), byte(i >> 8), 1}, msg, t0); err != nil {
				tb.Fatal(err)
			}
		}
	}
}

// heapPerCall — прирост живой кучи на один звонок (среднее по n звонкам).
func heapPerCall(tb testing.TB, n int, withChat bool) uint64 {
	tb.Helper()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	s := NewCallStore()
	fillCalls(tb, s, n, withChat)
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(s)
	if after.HeapAlloc < before.HeapAlloc {
		return 0
	}
	return (after.HeapAlloc - before.HeapAlloc) / uint64(n)
}

// TestCallMemoryFootprint оценивает память одного звонка (живая куча после
// GC). Цифры — в логе (go test -v -run TestCallMemoryFootprint); проверяются
// только грубые потолки, чтобы заметить случайный рост на порядок.
func TestCallMemoryFootprint(t *testing.T) {
	if testing.Short() {
		t.Skip("memory measurement")
	}
	const calls = 50
	bare := heapPerCall(t, calls, false)
	full := heapPerCall(t, calls, true)
	t.Logf("one call, 5 peers, no chat: ~%d B (%.1f KiB)", bare, float64(bare)/1024)
	t.Logf("one call, 5 peers, chat %d x %d cyrillic chars: ~%d B (%.1f KiB)",
		call.ChatHistorySize, call.ChatTextMaxLen, full, float64(full)/1024)
	if bare > 16<<10 {
		t.Errorf("bare call takes %d B, expected well under 16 KiB", bare)
	}
	// Текст — 200 × 2000 байт = 400 000 байт; накладные расходы — не больше 25 %.
	if full > 500_000 {
		t.Errorf("call with full chat takes %d B, expected under 500 000", full)
	}
}

func BenchmarkCallMemory(b *testing.B) {
	for _, withChat := range []bool{false, true} {
		b.Run(fmt.Sprintf("chat=%v", withChat), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				fillCalls(b, NewCallStore(), 1, withChat)
			}
			b.ReportMetric(float64(heapPerCall(b, 20, withChat)), "live-B/call")
		})
	}
}
