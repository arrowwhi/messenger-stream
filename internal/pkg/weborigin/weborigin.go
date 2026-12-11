// Package weborigin нормализует веб-origin («схема://хост[:порт]») для
// сравнения: PUBLIC_URL из конфига и заголовок Origin запроса должны
// совпадать независимо от регистра и явно указанного порта по умолчанию.
package weborigin

import (
	"net"
	"net/url"
	"strings"
)

// Normalize разбирает абсолютный http(s)-URL и возвращает его origin:
// схема и хост в нижнем регистре, порт по умолчанию (80 для http, 443 для
// https) убран, путь отброшен. ok=false — не абсолютный http(s)-URL.
func Normalize(raw string) (origin string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	return scheme + "://" + Host(scheme, u.Host), true
}

// Host приводит «хост[:порт]» к нижнему регистру и убирает порт по
// умолчанию для схемы.
func Host(scheme, hostport string) string {
	hostport = strings.ToLower(hostport)
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return hostport // порта нет
	}
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		if strings.Contains(host, ":") {
			return "[" + host + "]" // IPv6
		}
		return host
	}
	return hostport
}
