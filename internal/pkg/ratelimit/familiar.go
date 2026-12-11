package ratelimit

import (
	"fmt"
	"time"
)

// FamiliarMax — сколько знакомых адресов помнится на ключ. Новый адрес
// вытесняет тот, с которого входили раньше всех.
const FamiliarMax = 5

// familiarSet — знакомые адреса ключа и время последнего удачного входа с
// каждого (0 — пустое место).
type familiarSet struct {
	addrs [FamiliarMax]string
	seen  [FamiliarMax]int64
}

// Familiar — знакомые адреса ключа (логина): с них был удачный вход за
// последние TTL. Безопасен для параллельного использования.
type Familiar struct {
	s   *store[familiarSet]
	ttl int64
}

// NewFamiliar создаёт список знакомых адресов со сроком годности ttl.
func NewFamiliar(ttl time.Duration, o Options) (*Familiar, error) {
	if ttl <= 0 {
		return nil, fmt.Errorf("ratelimit %s: ttl must be positive", o.Name)
	}
	f := &Familiar{ttl: int64(ttl)}
	f.s = newStore[familiarSet](o, func(set *familiarSet, now int64) bool {
		for _, at := range set.seen {
			if at != 0 && now-at < f.ttl {
				return false
			}
		}
		return true
	}, func(*familiarSet, int64) bool { return false })
	return f, nil
}

// Remember отмечает удачный вход ключа с адреса addr.
func (f *Familiar) Remember(key, addr string) {
	f.s.do(key, true, func(set *familiarSet, _ bool, now int64) {
		oldest := 0
		for i := range set.addrs {
			if set.seen[i] != 0 && set.addrs[i] == addr {
				set.seen[i] = now
				return
			}
			if set.seen[i] < set.seen[oldest] {
				oldest = i
			}
		}
		set.addrs[oldest], set.seen[oldest] = addr, now
	})
}

// Known сообщает, входили ли в ключ с адреса addr за последние TTL.
func (f *Familiar) Known(key, addr string) bool {
	known := false
	f.s.do(key, false, func(set *familiarSet, _ bool, now int64) {
		for i := range set.addrs {
			if set.seen[i] != 0 && set.addrs[i] == addr && now-set.seen[i] < f.ttl {
				known = true
				return
			}
		}
	})
	return known
}

// Sweep удаляет ключи, у которых все адреса просрочены.
func (f *Familiar) Sweep() { f.s.Sweep() }

// Len — число ключей.
func (f *Familiar) Len() int { return f.s.Len() }
