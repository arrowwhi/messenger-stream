package ws

import "time"

// tokenBucket — ограничитель частоты кадров одного соединения: rate кадров в
// секунду в среднем и всплеск до burst. Используется только горутиной
// чтения соединения, поэтому без блокировок.
type tokenBucket struct {
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func newTokenBucket(rate float64, burst int) tokenBucket {
	return tokenBucket{rate: rate, burst: float64(burst), tokens: float64(burst)}
}

// allow забирает токен, если он есть.
func (b *tokenBucket) allow(now time.Time) bool {
	if !b.last.IsZero() {
		b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// strikeWindow считает отказы по частоте: limit отказов за window — пора
// закрывать соединение. Хранит время последних limit отказов по кругу.
type strikeWindow struct {
	window time.Duration
	times  []time.Time
	next   int
	count  int
}

func newStrikeWindow(limit int, window time.Duration) strikeWindow {
	return strikeWindow{window: window, times: make([]time.Time, limit)}
}

// add отмечает отказ и сообщает, уложились ли последние limit отказов в window.
func (s *strikeWindow) add(now time.Time) bool {
	s.times[s.next] = now
	s.next = (s.next + 1) % len(s.times)
	if s.count < len(s.times) {
		s.count++
	}
	if s.count < len(s.times) {
		return false
	}
	// next указывает на самый старый из последних limit отказов.
	return now.Sub(s.times[s.next]) <= s.window
}
