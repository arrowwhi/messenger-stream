package postgres

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/arrowwhi/messenger-stream/internal/config"
)

// pgxpoolDefaultConnectTimeout — что pgxpool v5.10 подставляет в копию конфига
// перед вызовом BeforeConnect, если таймаут не задан.
const pgxpoolDefaultConnectTimeout = 2 * time.Minute

func clearPGEnv(t *testing.T) {
	t.Helper()
	t.Setenv("PGAPPNAME", "")
	t.Setenv("PGCONNECT_TIMEOUT", "")
}

func TestHasExplicitConnectTimeout(t *testing.T) {
	tests := []struct {
		name string
		dsn  string
		env  string
		want bool
	}{
		{name: "url without timeout", dsn: "postgres://u:p@localhost:5432/db?sslmode=disable", want: false},
		{name: "key=value without timeout", dsn: "host=localhost user=u dbname=db sslmode=disable", want: false},
		{name: "url with timeout", dsn: "postgres://u:p@localhost/db?connect_timeout=9", want: true},
		{name: "key=value with timeout", dsn: "host=localhost user=u dbname=db connect_timeout=9", want: true},
		{name: "PGCONNECT_TIMEOUT", dsn: "postgres://u:p@localhost/db", env: "9", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearPGEnv(t)
			t.Setenv("PGCONNECT_TIMEOUT", tt.env)

			got, err := hasExplicitConnectTimeout(tt.dsn)
			if err != nil {
				t.Fatalf("hasExplicitConnectTimeout: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// TestConnDefaults вызывает хук так, как его вызывает pgxpool: на копии
// конфига, в которую пул уже подставил свой таймаут по умолчанию.
func TestConnDefaults(t *testing.T) {
	tests := []struct {
		name        string
		dsn         string
		wantAppName string
		wantTimeout time.Duration
	}{
		{
			name:        "url without params",
			dsn:         "postgres://u:p@localhost:5432/stream?sslmode=disable",
			wantAppName: applicationName,
			wantTimeout: connectTimeout,
		},
		{
			name:        "key=value without params",
			dsn:         "host=localhost port=5432 user=u password=p dbname=stream sslmode=disable",
			wantAppName: applicationName,
			wantTimeout: connectTimeout,
		},
		{
			name:        "url with explicit params",
			dsn:         "postgres://u:p@localhost:5432/stream?application_name=custom&connect_timeout=9",
			wantAppName: "custom",
			wantTimeout: 9 * time.Second,
		},
		{
			name:        "key=value with explicit params",
			dsn:         "host=localhost user=u dbname=stream application_name=custom connect_timeout=9",
			wantAppName: "custom",
			wantTimeout: 9 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearPGEnv(t)

			explicit, err := hasExplicitConnectTimeout(tt.dsn)
			if err != nil {
				t.Fatal(err)
			}

			cc, err := pgx.ParseConfig(tt.dsn)
			if err != nil {
				t.Fatalf("ParseConfig: %v", err)
			}
			// Так делает pgxpool перед BeforeConnect.
			if cc.ConnectTimeout <= 0 {
				cc.ConnectTimeout = pgxpoolDefaultConnectTimeout
			}

			if err := connDefaults(!explicit)(context.Background(), cc); err != nil {
				t.Fatalf("hook: %v", err)
			}

			if got := cc.RuntimeParams["application_name"]; got != tt.wantAppName {
				t.Errorf("application_name = %q, want %q", got, tt.wantAppName)
			}
			if cc.ConnectTimeout != tt.wantTimeout {
				t.Errorf("ConnectTimeout = %s, want %s", cc.ConnectTimeout, tt.wantTimeout)
			}
		})
	}
}

// silentServer — TCP-слушатель, который принимает соединения и ничего не
// отвечает: подключение к нему зависает на стартовом сообщении PostgreSQL.
// Не зависит от сети CI, в отличие от «недоступного» внешнего адреса.
func silentServer(t *testing.T) string {
	t.Helper()

	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	var (
		mu    sync.Mutex
		conns []net.Conn
		wg    sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
		}
	}()

	t.Cleanup(func() {
		_ = ln.Close()
		wg.Wait()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	})

	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
}

// connectElapsed пробует поднять настоящий пул и возвращает, через сколько
// пришла ошибка подключения.
func connectElapsed(t *testing.T, dsn string) time.Duration {
	t.Helper()

	// Страховка: если таймаут не сработает, тест не повиснет на 2 минуты pgxpool.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	start := time.Now()
	pool, err := NewPool(ctx, config.Postgres{DSN: dsn, MaxConns: 2, MinConns: 0})
	elapsed := time.Since(start)
	if err == nil {
		pool.Close()
		t.Fatal("NewPool to a silent server: want error")
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("connect timeout did not fire, test guard expired after %s: %v", elapsed, err)
	}
	t.Logf("NewPool failed after %s: %v", elapsed.Round(10*time.Millisecond), err)

	return elapsed
}

func TestNewPool_DefaultConnectTimeout(t *testing.T) {
	clearPGEnv(t)
	port := silentServer(t)

	elapsed := connectElapsed(t, "postgres://u:p@127.0.0.1:"+port+"/db?sslmode=disable")

	if elapsed < connectTimeout-500*time.Millisecond || elapsed > 15*time.Second {
		t.Errorf("NewPool failed after %s, want about %s", elapsed, connectTimeout)
	}
}

func TestNewPool_ExplicitConnectTimeoutIsKept(t *testing.T) {
	clearPGEnv(t)
	port := silentServer(t)

	elapsed := connectElapsed(t, "host=127.0.0.1 port="+port+" user=u dbname=db sslmode=disable connect_timeout=1")

	// Перетёртый таймаут дал бы 5 с.
	if elapsed < 800*time.Millisecond || elapsed > 3*time.Second {
		t.Errorf("NewPool failed after %s, want about 1s from connect_timeout=1", elapsed)
	}
}
