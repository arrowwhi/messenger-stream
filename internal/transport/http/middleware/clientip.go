package middleware

import (
	"context"
	"net/http"
	"net/netip"
	"strings"
)

// unknownAddr — ключ лимитов, если адрес клиента разобрать не удалось.
const unknownAddr = "unknown"

// ipv6PrefixBits — IPv6-адреса ключуются по /64: провайдер выдаёт абоненту
// целую подсеть /64 (часто /56), и внутри неё адрес меняется свободно
// (privacy extensions, RFC 8981). Лимит по отдельному адресу такой клиент
// обходит сменой адреса, а /64 — это один абонент.
const ipv6PrefixBits = 64

// ClientAddr определяет адрес клиента для лимитов частоты.
//
// За прокси (hops > 0) адрес берётся из X-Forwarded-For: hops-й элемент
// справа. Каждый доверенный прокси дописывает в конец адрес того, кто к нему
// подключился, поэтому правые hops элементов записаны нашими прокси, а всё
// левее мог прислать сам клиент. Так адрес не подделать, даже если прокси
// не стирает входящий X-Forwarded-For, а дописывает к нему. В Coolify перед
// приложением один Traefik — hops = 1; за Cloudflare добавится ещё один
// прокси — hops = 2.
//
// Без X-Forwarded-For, при элементах меньше hops или при hops = 0 —
// r.RemoteAddr (локальная разработка). RealIP библиотеки инфраструктуры
// получает то же число прокси (NewServer) и к этому моменту уже переписал
// RemoteAddr тем же правилом, поэтому оба пути дают один адрес; X-Forwarded-For
// здесь читается сам, чтобы ключ лимитов не зависел от настройки библиотеки.
// True-Client-IP и X-Real-IP не читаются: Traefik пропускает их от клиента.
//
// Адрес нормализуется (netip): IPv4 и IPv4-in-IPv6 — как IPv4, IPv6 — как
// подсеть /64. Неразборчивый адрес — "unknown" (один общий ключ).
func ClientAddr(r *http.Request, hops int) string {
	if hops > 0 {
		if raw, ok := forwardedFor(r.Header.Values("X-Forwarded-For"), hops); ok {
			if addr, ok := parseAddr(raw); ok {
				return normalizeAddr(addr)
			}
		}
	}
	if addr, ok := parseAddr(r.RemoteAddr); ok {
		return normalizeAddr(addr)
	}
	return unknownAddr
}

// forwardedFor возвращает hops-й элемент справа из всех заголовков
// X-Forwarded-For (несколько заголовков — как одна строка через запятую по
// порядку). Идёт справа налево без лишних выделений памяти. ok — false, если
// элементов меньше hops.
func forwardedFor(values []string, hops int) (string, bool) {
	n := 0
	for i := len(values) - 1; i >= 0; i-- {
		v := values[i]
		for {
			idx := strings.LastIndexByte(v, ',')
			if n++; n == hops {
				return strings.TrimSpace(v[idx+1:]), true
			}
			if idx < 0 {
				break
			}
			v = v[:idx]
		}
	}
	return "", false
}

// parseAddr разбирает «адрес», «адрес:порт» или «[адрес]:порт».
func parseAddr(s string) (netip.Addr, bool) {
	s = strings.TrimSpace(s)
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr, true
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr(), true
	}
	return netip.Addr{}, false
}

// normalizeAddr — ключ адреса: IPv4 как есть, IPv6 — подсеть /64.
func normalizeAddr(addr netip.Addr) string {
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	p, err := addr.Prefix(ipv6PrefixBits)
	if err != nil {
		return unknownAddr
	}
	return p.String()
}

// clientAddrKey — ключ контекста для адреса клиента.
type clientAddrKey struct{}

// WithClientAddr кладёт адрес клиента (результат ClientAddr) в контекст.
func WithClientAddr(ctx context.Context, addr string) context.Context {
	return context.WithValue(ctx, clientAddrKey{}, addr)
}

// ClientAddrFrom возвращает адрес клиента из контекста; его кладёт
// RateLimits.Guard. Нет — "unknown".
func ClientAddrFrom(ctx context.Context) string {
	if addr, ok := ctx.Value(clientAddrKey{}).(string); ok && addr != "" {
		return addr
	}
	return unknownAddr
}
