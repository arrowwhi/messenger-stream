package ratelimit

import (
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"
)

// clock — управляемые часы.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *clock { return &clock{now: time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func mustLimiter(t *testing.T, r Rate, o Options) *Limiter {
	t.Helper()
	l, err := NewLimiter(r, o)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func mustPenalty(t *testing.T, p PenaltyPolicy, o Options) *Penalty {
	t.Helper()
	pn, err := NewPenalty(p, o)
	if err != nil {
		t.Fatal(err)
	}
	return pn
}

func TestLimiter_BurstThenSteadyRate(t *testing.T) {
	c := newClock()
	l := mustLimiter(t, Rate{Count: 30, Per: 10 * time.Second, Burst: 30}, Options{MaxKeys: 100, Now: c.Now})

	for i := range 30 {
		if d := l.Allow("u1"); !d.Allowed {
			t.Fatalf("request %d denied: %+v", i+1, d)
		}
	}
	d := l.Allow("u1")
	if d.Allowed || !d.Started {
		t.Fatalf("31st: %+v, want first denial", d)
	}
	// Младший бит TAT — флаг, поэтому точность — до наносекунды на запрос.
	if want := 10 * time.Second / 30; d.RetryAfter > want || d.RetryAfter < want-time.Microsecond {
		t.Errorf("retry after %s, want ~%s", d.RetryAfter, want)
	}
	if d := l.Allow("u1"); d.Allowed || d.Started {
		t.Fatalf("32nd: %+v, want repeated denial without Started", d)
	}
	// Другой ключ не затронут.
	if d := l.Allow("u2"); !d.Allowed {
		t.Fatalf("other key denied: %+v", d)
	}

	c.Advance(10 * time.Second / 30)
	if d := l.Allow("u1"); !d.Allowed {
		t.Fatalf("after interval: %+v, want allowed", d)
	}
	if d := l.Allow("u1"); d.Allowed || !d.Started {
		t.Fatalf("after allowed request the next denial is Started again: %+v", d)
	}

	c.Advance(10 * time.Second)
	for i := range 30 {
		if d := l.Allow("u1"); !d.Allowed {
			t.Fatalf("after full period, request %d denied", i+1)
		}
	}
}

func TestLimiter_BurstSmallerThanCount(t *testing.T) {
	c := newClock()
	l := mustLimiter(t, Rate{Count: 60, Per: time.Minute, Burst: 30}, Options{MaxKeys: 100, Now: c.Now})
	for range 30 {
		if !l.Allow("a").Allowed {
			t.Fatal("burst denied")
		}
	}
	d := l.Allow("a")
	if d.Allowed || d.RetryAfter != time.Second {
		t.Fatalf("after burst: %+v, want denial for 1s", d)
	}
}

func TestLimiter_InvalidRate(t *testing.T) {
	for _, r := range []Rate{{}, {Count: 1, Per: time.Second}, {Count: 1, Burst: 1}, {Count: 10, Per: 1, Burst: 1}} {
		if _, err := NewLimiter(r, Options{MaxKeys: 1}); err == nil {
			t.Errorf("NewLimiter(%+v) = nil error", r)
		}
	}
}

var loginPolicy = PenaltyPolicy{Threshold: 5, Window: time.Minute, Block: time.Minute, MaxBlock: 15 * time.Minute}

func TestPenalty_BlockGrowsToCap(t *testing.T) {
	c := newClock()
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: 100, Now: c.Now})

	want := []time.Duration{1, 2, 4, 8, 15, 15}
	for round, w := range want {
		for i := range 4 {
			if d := pn.Failure("k"); !d.Allowed {
				t.Fatalf("round %d failure %d: blocked early %+v", round, i+1, d)
			}
		}
		d := pn.Failure("k")
		if d.Allowed || !d.Started || d.RetryAfter != w*time.Minute {
			t.Fatalf("round %d: %+v, want block %dm started", round, d, w)
		}
		if chk := pn.Check("k"); chk.Allowed || chk.RetryAfter != w*time.Minute {
			t.Fatalf("round %d Check: %+v", round, chk)
		}
		if d := pn.Failure("k"); d.Allowed || d.Started {
			t.Fatalf("round %d: failure during block %+v, want blocked, not started", round, d)
		}
		c.Advance(w * time.Minute)
		if chk := pn.Check("k"); !chk.Allowed {
			t.Fatalf("round %d: still blocked after pause", round)
		}
	}
}

func TestPenalty_WindowExpires(t *testing.T) {
	c := newClock()
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: 100, Now: c.Now})
	for range 4 {
		pn.Failure("k")
	}
	c.Advance(time.Minute)
	for i := range 4 {
		if d := pn.Failure("k"); !d.Allowed {
			t.Fatalf("failure %d in new window blocked", i+1)
		}
	}
	if d := pn.Failure("k"); d.Allowed {
		t.Fatal("5th failure in window not blocked")
	}
}

func TestPenalty_SeriesResetsAfterQuiet(t *testing.T) {
	c := newClock()
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: 100, Now: c.Now})
	block := func() time.Duration {
		var d Decision
		for range 5 {
			d = pn.Failure("k")
		}
		return d.RetryAfter
	}
	if got := block(); got != time.Minute {
		t.Fatalf("first block %s", got)
	}
	c.Advance(time.Minute)
	if got := block(); got != 2*time.Minute {
		t.Fatalf("second block %s, want 2m", got)
	}
	// Тишина дольше потолка после конца блокировки — серия забыта.
	c.Advance(2*time.Minute + 15*time.Minute + time.Second)
	if got := block(); got != time.Minute {
		t.Fatalf("block after quiet period %s, want 1m", got)
	}
}

func TestPenalty_SuccessResets(t *testing.T) {
	c := newClock()
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: 100, Now: c.Now})
	for range 5 {
		pn.Failure("k")
	}
	pn.Success("k")
	if d := pn.Check("k"); !d.Allowed {
		t.Fatal("blocked after Success")
	}
	if pn.Len() != 0 {
		t.Fatalf("Len %d after Success", pn.Len())
	}
}

func TestPenalty_CheckDoesNotCreate(t *testing.T) {
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: 100})
	pn.Check("k")
	if pn.Len() != 0 {
		t.Fatalf("Check created a key")
	}
}

func TestPenalty_InvalidPolicy(t *testing.T) {
	bad := loginPolicy
	bad.MaxBlock = time.Second
	if _, err := NewPenalty(bad, Options{MaxKeys: 1}); err == nil {
		t.Error("MaxBlock < Block accepted")
	}
	if _, err := NewPenalty(PenaltyPolicy{}, Options{MaxKeys: 1}); err == nil {
		t.Error("zero policy accepted")
	}
}

func TestPenalty_ReserveRelease(t *testing.T) {
	c := newClock()
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: 100, Now: c.Now})

	ds := make([]Decision, 0, 4)
	for range 4 {
		d := pn.Reserve("k")
		if !d.Allowed || d.Started {
			t.Fatalf("reserve below threshold: %+v", d)
		}
		ds = append(ds, d)
	}
	// Удачная попытка снимает свой резерв: снова 3 неудачи.
	pn.Release("k", ds[3])
	if d := pn.Reserve("k"); !d.Allowed || d.Started {
		t.Fatalf("4th after release: %+v", d)
	}
	// Пятый резерв начинает блокировку, но сама попытка разрешена.
	fifth := pn.Reserve("k")
	if !fifth.Allowed || !fifth.Started || fifth.RetryAfter != time.Minute {
		t.Fatalf("5th reserve: %+v, want allowed and block started", fifth)
	}
	if d := pn.Reserve("k"); d.Allowed {
		t.Fatalf("reserve during block: %+v", d)
	}
	// Пятая попытка оказалась удачной — блокировка снята, серия не растёт.
	pn.Release("k", fifth)
	if d := pn.Check("k"); !d.Allowed {
		t.Fatalf("still blocked after release: %+v", d)
	}
	c.Advance(time.Second)
	if d := pn.Failure("k"); d.Allowed || d.RetryAfter != time.Minute {
		t.Fatalf("next failure: %+v, want 1m block again", d)
	}
	// Отмена старого резерва не трогает новую блокировку.
	pn.Release("k", fifth)
	if d := pn.Check("k"); d.Allowed {
		t.Fatal("stale release lifted a newer block")
	}
	// Отказ и Failure ничего не резервируют.
	pn.Release("k", pn.Reserve("k"))
	if d := pn.Check("k"); d.Allowed {
		t.Fatal("release of a denied reserve lifted the block")
	}
}

func TestPenalty_ReserveIsAtomic(t *testing.T) {
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: 100})
	const n = 30
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		allowed int
		start   = make(chan struct{})
	)
	for range n {
		wg.Go(func() {
			<-start
			if pn.Reserve("k").Allowed {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		})
	}
	close(start)
	wg.Wait()
	if allowed != loginPolicy.Threshold {
		t.Fatalf("%d of %d parallel attempts allowed, want %d", allowed, n, loginPolicy.Threshold)
	}
}

func TestFamiliar(t *testing.T) {
	c := newClock()
	f, err := NewFamiliar(30*24*time.Hour, Options{MaxKeys: 100, Now: c.Now})
	if err != nil {
		t.Fatal(err)
	}
	if f.Known("anna", "1.1.1.1") {
		t.Fatal("unknown address reported as known")
	}
	f.Remember("anna", "1.1.1.1")
	if !f.Known("anna", "1.1.1.1") || f.Known("boris", "1.1.1.1") || f.Known("anna", "2.2.2.2") {
		t.Fatal("Known mismatch after Remember")
	}

	// Пять адресов помещаются, шестой вытесняет самый давний (1.1.1.1).
	for i := 2; i <= 6; i++ {
		c.Advance(time.Hour)
		f.Remember("anna", fmt.Sprintf("%d.%d.%d.%d", i, i, i, i))
	}
	if f.Known("anna", "1.1.1.1") {
		t.Error("oldest address not evicted")
	}
	for i := 2; i <= 6; i++ {
		if !f.Known("anna", fmt.Sprintf("%d.%d.%d.%d", i, i, i, i)) {
			t.Errorf("address %d forgotten", i)
		}
	}

	// Повторный вход обновляет срок.
	c.Advance(29 * 24 * time.Hour)
	f.Remember("anna", "6.6.6.6")
	c.Advance(2 * 24 * time.Hour)
	if f.Known("anna", "2.2.2.2") {
		t.Error("address older than TTL still known")
	}
	if !f.Known("anna", "6.6.6.6") {
		t.Error("refreshed address forgotten")
	}

	c.Advance(31 * 24 * time.Hour)
	f.Sweep()
	if f.Len() != 0 {
		t.Errorf("Len %d after all addresses expired", f.Len())
	}
}

func TestSweep(t *testing.T) {
	c := newClock()
	l := mustLimiter(t, Rate{Count: 1, Per: time.Minute, Burst: 1}, Options{MaxKeys: 100, Now: c.Now})
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: 100, Now: c.Now})
	l.Allow("a")
	pn.Failure("a")
	for range 5 {
		pn.Failure("b")
	}
	l.Sweep()
	pn.Sweep()
	if l.Len() != 1 || pn.Len() != 2 {
		t.Fatalf("swept too early: limiter %d, penalty %d", l.Len(), pn.Len())
	}

	c.Advance(time.Minute)
	l.Sweep()
	pn.Sweep()
	// «a» — окно неудач истекло; «b» — блокировка кончилась, но серия
	// помнится до тишины дольше потолка.
	if l.Len() != 0 || pn.Len() != 1 {
		t.Fatalf("after a minute: limiter %d, penalty %d, want 0 and 1", l.Len(), pn.Len())
	}
	c.Advance(15*time.Minute + time.Second)
	pn.Sweep()
	if pn.Len() != 0 {
		t.Fatalf("penalty %d after quiet period, want 0", pn.Len())
	}
}

func TestEviction_PrefersIdleOverBlocked(t *testing.T) {
	c := newClock()
	var full []string
	// По два ключа на шард.
	pn := mustPenalty(t, loginPolicy, Options{
		Name: "login", MaxKeys: 2 * shardCount, Now: c.Now,
		OnFull: func(name string) { full = append(full, name) },
	})

	// Ключи одного шарда.
	var same []string
	for i := 0; len(same) < 4; i++ {
		k := fmt.Sprintf("k%d", i)
		if len(same) == 0 || pn.s.shardOf(k) == pn.s.shardOf(same[0]) {
			same = append(same, k)
		}
	}
	blocked, idle, third, fourth := same[0], same[1], same[2], same[3]

	for range 5 {
		pn.Failure(blocked)
	}
	c.Advance(time.Second)
	pn.Failure(idle)
	if len(full) != 0 {
		t.Fatalf("OnFull before the shard is full: %v", full)
	}

	// Новичок вытесняет idle-запись, хотя заблокированная использовалась раньше.
	c.Advance(time.Second)
	pn.Failure(third)
	if d := pn.Check(blocked); d.Allowed {
		t.Fatal("blocked key evicted while an idle one was available")
	}
	if pn.s.shardOf(idle).m[idle] != nil {
		t.Fatal("idle key not evicted")
	}
	if len(full) != 1 || full[0] != "login" {
		t.Fatalf("OnFull calls %v, want one for login", full)
	}

	c.Advance(time.Second)
	pn.Failure(fourth)
	if d := pn.Check(blocked); d.Allowed {
		t.Fatal("blocked key evicted by the second newcomer")
	}
	if len(full) != 1 {
		t.Fatalf("OnFull called %d times within a minute, want 1", len(full))
	}

	c.Advance(time.Minute)
	pn.Failure(fmt.Sprintf("%s-again", fourth))
	if got := pn.Len(); got > 2*shardCount {
		t.Fatalf("Len %d over MaxKeys", got)
	}
}

func TestEviction_BlockedLastResort(t *testing.T) {
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: shardCount})
	var same []string
	for i := 0; len(same) < 2; i++ {
		k := fmt.Sprintf("k%d", i)
		if len(same) == 0 || pn.s.shardOf(k) == pn.s.shardOf(same[0]) {
			same = append(same, k)
		}
	}
	for range 5 {
		pn.Failure(same[0])
	}
	// В шарде только заблокированная запись — вытесняется она.
	pn.Failure(same[1])
	if d := pn.Check(same[0]); !d.Allowed {
		t.Fatal("full shard of blocked keys did not make room")
	}
}

func TestEviction_BoundsKeys(t *testing.T) {
	l := mustLimiter(t, Rate{Count: 1, Per: time.Hour, Burst: 1}, Options{MaxKeys: 160})
	for i := range 10_000 {
		l.Allow(fmt.Sprintf("key-%d", i))
	}
	if got := l.Len(); got > 160 {
		t.Fatalf("Len %d over MaxKeys 160", got)
	}
}

func TestRunJanitor(t *testing.T) {
	c := newClock()
	l := mustLimiter(t, Rate{Count: 1, Per: time.Millisecond, Burst: 1}, Options{MaxKeys: 10, Now: c.Now})
	l.Allow("a")
	c.Advance(time.Second)

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunJanitor(stop, time.Millisecond, l)
	}()
	deadline := time.After(5 * time.Second)
	for l.Len() != 0 {
		select {
		case <-deadline:
			t.Fatal("janitor did not sweep")
		case <-time.After(time.Millisecond):
		}
	}
	close(stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("janitor did not stop")
	}
}

func TestConcurrentUse(t *testing.T) {
	l := mustLimiter(t, Rate{Count: 100, Per: time.Second, Burst: 100}, Options{MaxKeys: 64})
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: 64})
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 500 {
				k := fmt.Sprintf("%d-%d", g, i%50)
				l.Allow(k)
				pn.Failure(k)
				pn.Check(k)
				if i%7 == 0 {
					pn.Success(k)
					l.Sweep()
				}
			}
		})
	}
	wg.Wait()
}

// TestMemoryPerKey печатает оценку памяти на ключ (для docs/ARCHITECTURE.md).
// Только с -v; результат не проверяется — он зависит от рантайма.
func TestMemoryPerKey(t *testing.T) {
	if testing.Short() {
		t.Skip("memory estimate")
	}
	const n = 10_000
	measure := func(fill func(i int)) float64 {
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for i := range n {
			fill(i)
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		return float64(after.HeapAlloc-before.HeapAlloc) / n
	}
	l := mustLimiter(t, Rate{Count: 1, Per: time.Hour, Burst: 1}, Options{MaxKeys: n})
	pn := mustPenalty(t, loginPolicy, Options{MaxKeys: n})
	f, _ := NewFamiliar(time.Hour, Options{MaxKeys: n})
	tl := measure(func(i int) { l.Allow(fmt.Sprintf("203.0.113.%d|%d", i%256, i)) })
	tp := measure(func(i int) { pn.Failure(fmt.Sprintf("login-%d|203.0.113.%d", i, i%256)) })
	tf := measure(func(i int) { f.Remember(fmt.Sprintf("login-%d", i), "203.0.113.1") })
	t.Logf("bytes per key: limiter %.0f, penalty %.0f, familiar %.0f", tl, tp, tf)
	runtime.KeepAlive(l)
	runtime.KeepAlive(pn)
	runtime.KeepAlive(f)
}
