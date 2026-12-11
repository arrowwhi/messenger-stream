package ratelimit

import (
	"fmt"
	"time"
)

// PenaltyPolicy — счётчик неудач: Threshold неудач за окно Window →
// блокировка на Block; каждая следующая блокировка подряд вдвое дольше
// предыдущей, но не дольше MaxBlock.
type PenaltyPolicy struct {
	Threshold int
	Window    time.Duration
	Block     time.Duration
	MaxBlock  time.Duration
}

// maxStrikes — предел счётчика блокировок подряд: дальше пауза всё равно
// упирается в MaxBlock, а сдвиг не переполняется.
const maxStrikes = 30

// penaltyState — состояние ключа (≈ 32 байта).
type penaltyState struct {
	// windowStart — начало текущего окна подсчёта неудач.
	windowStart int64
	// blockedUntil — конец блокировки (0 — не было).
	blockedUntil int64
	// lastFailure — время последней неудачи.
	lastFailure int64
	// failures — неудач в текущем окне.
	failures int32
	// strikes — блокировок подряд в текущей серии.
	strikes int32
}

// Penalty — счётчик неудач с нарастающей паузой. Безопасен для параллельного
// использования.
//
// Правило серии: блокировки идут «подряд», пока ключ не затихнет. Если с
// момента последней активности — конца последней блокировки или последней
// неудачи, что позже, — прошло больше MaxBlock, серия забывается и следующая
// блокировка снова длится Block. Так постоянный перебор упирается в потолок,
// а владелец, ошибившийся раз в несколько дней, каждый раз начинает с
// короткой паузы.
type Penalty struct {
	s *store[penaltyState]
	p PenaltyPolicy
}

// NewPenalty создаёт счётчик неудач. Все поля политики должны быть
// положительными, MaxBlock — не меньше Block.
func NewPenalty(p PenaltyPolicy, o Options) (*Penalty, error) {
	if p.Threshold <= 0 || p.Window <= 0 || p.Block <= 0 || p.MaxBlock < p.Block {
		return nil, fmt.Errorf("ratelimit %s: invalid penalty policy", o.Name)
	}
	pn := &Penalty{p: p}
	pn.s = newStore[penaltyState](o, pn.expired, func(st *penaltyState, now int64) bool {
		return st.blockedUntil > now
	})
	return pn, nil
}

// Check сообщает, заблокирован ли ключ сейчас. Ничего не учитывает и не
// заводит записей.
func (pn *Penalty) Check(key string) Decision {
	d := Decision{Allowed: true}
	pn.s.do(key, false, func(st *penaltyState, _ bool, now int64) {
		if st.blockedUntil > now {
			d = Decision{RetryAfter: time.Duration(st.blockedUntil - now)}
		}
	})
	return d
}

// Failure учитывает неудачу. Allowed == false — ключ заблокирован: эта
// неудача начала блокировку (Started) или блокировка уже шла.
func (pn *Penalty) Failure(key string) Decision {
	d := Decision{Allowed: true}
	pn.s.do(key, true, func(st *penaltyState, _ bool, now int64) {
		if st.blockedUntil > now {
			d = Decision{RetryAfter: time.Duration(st.blockedUntil - now)}
			return
		}
		if st.strikes > 0 && now-pn.lastActivity(st) > int64(pn.p.MaxBlock) {
			st.strikes = 0
		}
		if st.failures == 0 || now-st.windowStart >= int64(pn.p.Window) {
			st.windowStart, st.failures = now, 0
		}
		st.failures++
		st.lastFailure = now
		if int(st.failures) < pn.p.Threshold {
			return
		}

		block := pn.blockFor(st.strikes)
		st.blockedUntil = now + int64(block)
		st.strikes = min(st.strikes+1, maxStrikes)
		st.failures, st.windowStart = 0, 0
		d = Decision{RetryAfter: block, Started: true}
	})
	return d
}

// Success сбрасывает ключ: счётчик, блокировку и серию.
func (pn *Penalty) Success(key string) { pn.s.delete(key) }

// blockFor — длительность блокировки номер strikes+1 в серии: Block·2^strikes,
// но не больше MaxBlock.
func (pn *Penalty) blockFor(strikes int32) time.Duration {
	block := pn.p.Block
	for range strikes {
		if block >= pn.p.MaxBlock/2 {
			return pn.p.MaxBlock
		}
		block *= 2
	}
	return min(block, pn.p.MaxBlock)
}

// lastActivity — конец последней блокировки или последняя неудача, что позже.
func (pn *Penalty) lastActivity(st *penaltyState) int64 {
	return max(st.blockedUntil, st.lastFailure)
}

// expired — запись ничего не ограничивает и ничего не помнит: блокировки нет,
// окно неудач истекло, серия забыта.
func (pn *Penalty) expired(st *penaltyState, now int64) bool {
	if st.blockedUntil > now {
		return false
	}
	if st.failures > 0 && now-st.windowStart < int64(pn.p.Window) {
		return false
	}
	return st.strikes == 0 || now-pn.lastActivity(st) > int64(pn.p.MaxBlock)
}

// Sweep удаляет отжившие ключи.
func (pn *Penalty) Sweep() { pn.s.Sweep() }

// Len — число ключей.
func (pn *Penalty) Len() int { return pn.s.Len() }
