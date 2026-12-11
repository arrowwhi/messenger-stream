package ratelimit

import (
	"hash/maphash"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// shardCount — число шардов хранилища: меньше конкуренции за мьютекс.
	shardCount = 16
	// evictSample — сколько записей шарда смотреть при вытеснении.
	evictSample = 8
	// fullWarnEvery — OnFull вызывается не чаще этого.
	fullWarnEvery = time.Minute
	// minPerShard — нижний предел ёмкости шарда.
	minPerShard = 1
)

// Options — общие настройки хранилища.
type Options struct {
	// Name — имя политики: передаётся в OnFull.
	Name string
	// MaxKeys — предел ключей в хранилище (делится между шардами поровну).
	MaxKeys int
	// Now — часы; nil — time.Now.
	Now func() time.Time
	// OnFull вызывается при вытеснении из переполненного хранилища, но не
	// чаще раза в минуту на хранилище; nil — молча.
	OnFull func(name string)
}

// Decision — ответ лимитера.
type Decision struct {
	// Allowed — запрос можно выполнять.
	Allowed bool
	// RetryAfter — через сколько можно повторить (при Allowed == false).
	RetryAfter time.Duration
	// Started — этот вызов первым получил отказ (Limiter) или начал блокировку
	// (Penalty). По нему пишется одна запись в лог, а не по каждому отказу.
	Started bool

	// reserved, windowStart, until — резерв Penalty.Reserve: что отменять в
	// Penalty.Release.
	reserved    bool
	windowStart int64
	until       int64
}

// Sweeper — то, что умеет удалять отжившие записи (все типы пакета).
type Sweeper interface {
	Sweep()
}

// RunJanitor вызывает Sweep у всех хранилищ раз в interval, пока не закрыт
// stop.
func RunJanitor(stop <-chan struct{}, interval time.Duration, stores ...Sweeper) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			for _, s := range stores {
				s.Sweep()
			}
		}
	}
}

// slot — запись хранилища: значение и время последнего обращения (для
// вытеснения самой давно не использованной).
type slot[V any] struct {
	v    V
	used int64
}

type shard[V any] struct {
	mu sync.Mutex
	m  map[string]*slot[V]
}

// store — ограниченная карта ключ → значение на shardCount шардах.
//
// expired сообщает, что запись больше ничего не ограничивает и её можно
// удалить; pinned — что запись держит активную блокировку и вытесняется
// только если в выборке нет других.
type store[V any] struct {
	name     string
	perShard int
	now      func() time.Time
	onFull   func(string)
	expired  func(v *V, now int64) bool
	pinned   func(v *V, now int64) bool
	lastFull atomic.Int64
	// seed — случайная соль хеша шардов (своя в каждом процессе): ключи
	// приходят от клиента, и без соли можно подобрать ключи одного шарда и
	// вытеснять из него чужие записи.
	seed   maphash.Seed
	shards [shardCount]shard[V]
}

func newStore[V any](o Options, expired, pinned func(v *V, now int64) bool) *store[V] {
	s := &store[V]{
		name:     o.Name,
		perShard: max((o.MaxKeys+shardCount-1)/shardCount, minPerShard),
		now:      o.Now,
		onFull:   o.OnFull,
		expired:  expired,
		pinned:   pinned,
		seed:     maphash.MakeSeed(),
	}
	if s.now == nil {
		s.now = time.Now
	}
	for i := range s.shards {
		s.shards[i].m = make(map[string]*slot[V])
	}
	return s
}

// shardOf — шард ключа по хешу maphash с солью процесса.
func (s *store[V]) shardOf(key string) *shard[V] {
	return &s.shards[maphash.String(s.seed, key)%shardCount]
}

// do вызывает fn под мьютексом шарда. create — завести запись, если её нет
// (при переполнении шарда сначала вытесняется другая); без create fn
// получает нулевое значение, которое не сохраняется. found — запись уже была.
func (s *store[V]) do(key string, create bool, fn func(v *V, found bool, now int64)) {
	now := s.now().UnixNano()
	sh := s.shardOf(key)
	sh.mu.Lock()
	defer sh.mu.Unlock()

	sl, found := sh.m[key]
	if !found {
		if !create {
			var zero V
			fn(&zero, false, now)
			return
		}
		if len(sh.m) >= s.perShard {
			s.evictLocked(sh, now)
		}
		sl = &slot[V]{}
		sh.m[key] = sl
	}
	sl.used = now
	fn(&sl.v, found, now)
}

// delete удаляет ключ.
func (s *store[V]) delete(key string) {
	sh := s.shardOf(key)
	sh.mu.Lock()
	delete(sh.m, key)
	sh.mu.Unlock()
}

// evictLocked освобождает место в шарде: из выборки до evictSample записей
// (порядок обхода карты в Go случайный) удаляется отжившая, иначе самая давно
// не использованная без активной блокировки, иначе — самая давно не
// использованная вообще.
func (s *store[V]) evictLocked(sh *shard[V], now int64) {
	var (
		victim, pinnedVictim string
		victimUsed           int64
		pinnedUsed           int64
		haveVictim, havePin  bool
		seen                 int
	)
	for k, sl := range sh.m {
		if s.expired(&sl.v, now) {
			delete(sh.m, k)
			return
		}
		if s.pinned(&sl.v, now) {
			if !havePin || sl.used < pinnedUsed {
				pinnedVictim, pinnedUsed, havePin = k, sl.used, true
			}
		} else if !haveVictim || sl.used < victimUsed {
			victim, victimUsed, haveVictim = k, sl.used, true
		}
		if seen++; seen >= evictSample {
			break
		}
	}
	switch {
	case haveVictim:
		delete(sh.m, victim)
	case havePin:
		delete(sh.m, pinnedVictim)
	}
	s.warnFull(now)
}

// warnFull вызывает OnFull не чаще раза в fullWarnEvery.
func (s *store[V]) warnFull(now int64) {
	if s.onFull == nil {
		return
	}
	last := s.lastFull.Load()
	if last != 0 && now-last < int64(fullWarnEvery) {
		return
	}
	if s.lastFull.CompareAndSwap(last, now) {
		s.onFull(s.name)
	}
}

// Sweep удаляет записи, которые больше ничего не ограничивают.
func (s *store[V]) Sweep() {
	now := s.now().UnixNano()
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.Lock()
		for k, sl := range sh.m {
			if s.expired(&sl.v, now) {
				delete(sh.m, k)
			}
		}
		sh.mu.Unlock()
	}
}

// Len — число записей (для тестов и оценки памяти).
func (s *store[V]) Len() int {
	n := 0
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.Lock()
		n += len(sh.m)
		sh.mu.Unlock()
	}
	return n
}
