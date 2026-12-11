package ratelimit

import (
	"fmt"
	"time"
)

// Rate — лимит частоты: в среднем Count запросов за Per, подряд — до Burst.
// Burst = Count — классическое «N за период»: после всплеска в N запросов
// следующий разрешается через Per/Count.
type Rate struct {
	Count int
	Per   time.Duration
	Burst int
}

// Limiter — лимит частоты по алгоритму GCRA. Безопасен для параллельного
// использования.
type Limiter struct {
	s *store[int64]
	// interval — промежуток между запросами в среднем (Per/Count), нс.
	interval int64
	// tolerance — сколько TAT может уйти вперёд от текущего времени
	// (Burst·interval), нс.
	tolerance int64
}

// loggedBit — младший бит TAT: «после последнего разрешённого запроса уже был
// отказ». Одна наносекунда точности ничего не меняет, зато флаг не занимает
// места.
const loggedBit = 1

// NewLimiter создаёт лимитер. Count, Per и Burst должны быть положительными.
func NewLimiter(r Rate, o Options) (*Limiter, error) {
	if r.Count <= 0 || r.Per <= 0 || r.Burst <= 0 {
		return nil, fmt.Errorf("ratelimit %s: count, per and burst must be positive", o.Name)
	}
	interval := int64(r.Per) / int64(r.Count)
	if interval <= 0 {
		return nil, fmt.Errorf("ratelimit %s: rate is too high", o.Name)
	}
	l := &Limiter{interval: interval, tolerance: interval * int64(r.Burst)}
	l.s = newStore[int64](o,
		// Отжила: TAT в прошлом — ключ уже может сделать полный всплеск,
		// помнить нечего.
		func(tat *int64, now int64) bool { return *tat&^loggedBit <= now },
		// «Блокировка»: следующий запрос получил бы отказ.
		func(tat *int64, now int64) bool { return *tat&^loggedBit+l.interval-l.tolerance > now },
	)
	return l, nil
}

// Allow решает, можно ли выполнить запрос с ключом key, и при разрешении
// учитывает его. Started у отказа — первый отказ после последнего
// разрешённого запроса.
func (l *Limiter) Allow(key string) Decision {
	var d Decision
	l.s.do(key, true, func(stored *int64, _ bool, now int64) {
		logged := *stored&loggedBit != 0
		tat := max(*stored&^loggedBit, now)
		next := tat + l.interval
		allowAt := next - l.tolerance
		if now < allowAt {
			d = Decision{RetryAfter: time.Duration(allowAt - now), Started: !logged}
			*stored = tat | loggedBit
			return
		}
		d.Allowed = true
		*stored = next &^ loggedBit
	})
	return d
}

// Sweep удаляет ключи, которые уже могут сделать полный всплеск.
func (l *Limiter) Sweep() { l.s.Sweep() }

// Len — число ключей.
func (l *Limiter) Len() int { return l.s.Len() }
