package ws

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// TestHub_MemoryPerIdleConnection — замер памяти на простаивающее
// аутентифицированное соединение. По умолчанию пропускается (долгий, шумит
// под -race); запуск:
//
//	WS_MEM_TEST=1 go test -count=1 -run TestHub_MemoryPerIdleConnection -v ./internal/transport/ws/
//
// Что входит в цифру: прирост HeapInuse + StackInuse всего процесса теста
// после открытия N соединений через loopback и полной сборки мусора, то есть
// серверная сторона (горутина обработчика, писатель, буферы bufio от
// http.Server, состояние coder/websocket, таймер простоя, запись в реестре)
// плюс клиентская. Клиент нарочно минимальный: голый net.Conn с ручным
// рукопожатием, без горутин и без библиотеки WebSocket, — его доля это
// net.Conn и запись в netpoll (сотни байт). Память ядра под сокеты сюда не
// входит.
func TestHub_MemoryPerIdleConnection(t *testing.T) {
	if os.Getenv("WS_MEM_TEST") == "" {
		t.Skip("set WS_MEM_TEST=1 to measure memory per idle connection")
	}
	const n = 500
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	env := startHub(t, HubConfig{}, Deps{})
	for i := range n {
		env.auth.add(fmt.Sprintf("tok-%d", i), int64(i+1), int64(i+1))
	}
	addr := strings.TrimPrefix(env.srv.URL, "http://")

	// Прогрев: одно соединение, чтобы пулы и ленивые структуры уже были.
	warm := rawDial(ctx, t, addr, "tok-0")
	waitFor(ctx, t, "warm-up connection", func() bool { return env.hub.connCount() == 1 })

	before, gBefore := memSnapshot()
	var mBefore runtime.MemStats
	runtime.ReadMemStats(&mBefore)

	conns := make([]net.Conn, 0, n-1)
	for i := 1; i < n; i++ {
		conns = append(conns, rawDial(ctx, t, addr, fmt.Sprintf("tok-%d", i)))
	}
	waitFor(ctx, t, "all connections registered", func() bool { return env.hub.connCount() == n })
	time.Sleep(200 * time.Millisecond) // ready записан, писатели ждут

	after, gAfter := memSnapshot()
	var mAfter runtime.MemStats
	runtime.ReadMemStats(&mAfter)
	opened := n - 1
	perConn := float64(after-before) / float64(opened)
	t.Logf("%d idle connections: heap+stack in use +%d KiB, %.1f KiB per connection "+
		"(heap %.1f KiB, stack %.1f KiB), %.2f goroutines per connection",
		opened, (after-before)>>10, perConn/1024,
		float64(mAfter.HeapInuse-mBefore.HeapInuse)/float64(opened)/1024,
		float64(mAfter.StackInuse-mBefore.StackInuse)/float64(opened)/1024,
		float64(gAfter-gBefore)/float64(opened))
	if perConn > 60<<10 {
		t.Errorf("%.1f KiB per connection, over the 60 KiB budget", perConn/1024)
	}

	runtime.KeepAlive(warm)
	runtime.KeepAlive(conns)
	for _, c := range append(conns, warm) {
		_ = c.Close()
	}
}

// memSnapshot — HeapInuse+StackInuse после сборки мусора и число горутин.
func memSnapshot() (uint64, int) {
	runtime.GC()
	debug.FreeOSMemory()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapInuse + m.StackInuse, runtime.NumGoroutine()
}

// rawDial — минимальный клиент: рукопожатие руками, без горутин. Ждёт
// только строку статуса 101; ready сервера остаётся в буфере сокета.
func rawDial(ctx context.Context, t *testing.T, addr, token string) net.Conn {
	t.Helper()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	req := "GET /ws HTTP/1.1\r\nHost: " + addr + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n" +
		"Cookie: stream_session=" + token + "\r\n\r\n"
	if _, err := c.Write([]byte(req)); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	buf := make([]byte, 12)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(buf); err != nil || !bytes.HasPrefix(buf, []byte("HTTP/1.1 101")) {
		t.Fatalf("handshake: %q, %v", buf, err)
	}
	_ = c.SetReadDeadline(time.Time{})
	return c
}
