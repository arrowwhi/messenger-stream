package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientAddr(t *testing.T) {
	tests := []struct {
		name   string
		hops   int
		remote string
		xff    []string
		extra  map[string]string
		want   string
	}{
		{name: "no proxy, remote with port", hops: 0, remote: "203.0.113.7:51234", want: "203.0.113.7"},
		{name: "no proxy ignores xff", hops: 0, remote: "203.0.113.7:1", xff: []string{"198.51.100.1"}, want: "203.0.113.7"},
		{name: "remote rewritten by RealIP, no port", hops: 0, remote: "198.51.100.9", want: "198.51.100.9"},
		{name: "one proxy", hops: 1, remote: "10.0.1.5:4000", xff: []string{"203.0.113.7"}, want: "203.0.113.7"},
		{
			name: "one proxy, spoofed left element", hops: 1, remote: "10.0.1.5:4000",
			xff: []string{"1.2.3.4, 203.0.113.7"}, want: "203.0.113.7",
		},
		{
			name: "one proxy, spoofed in a separate header", hops: 1, remote: "10.0.1.5:4000",
			xff: []string{"1.2.3.4", "203.0.113.7"}, want: "203.0.113.7",
		},
		{
			name: "two proxies (cloudflare + traefik)", hops: 2, remote: "10.0.1.5:4000",
			xff: []string{"1.2.3.4, 203.0.113.7, 172.70.1.1"}, want: "203.0.113.7",
		},
		{
			name: "true-client-ip and x-real-ip are ignored", hops: 1, remote: "10.0.1.5:4000",
			xff:   []string{"203.0.113.7"},
			extra: map[string]string{"True-Client-IP": "9.9.9.9", "X-Real-IP": "8.8.8.8"},
			want:  "203.0.113.7",
		},
		{
			name: "true-client-ip without xff falls back to remote", hops: 1, remote: "10.0.1.5:4000",
			extra: map[string]string{"True-Client-IP": "9.9.9.9"}, want: "10.0.1.5",
		},
		{name: "fewer elements than hops", hops: 2, remote: "10.0.1.5:4000", xff: []string{"203.0.113.7"}, want: "10.0.1.5"},
		{name: "garbage element falls back to remote", hops: 1, remote: "10.0.1.5:4000", xff: []string{"evil"}, want: "10.0.1.5"},
		{name: "element with port", hops: 1, remote: "10.0.1.5:4000", xff: []string{"203.0.113.7:5555"}, want: "203.0.113.7"},
		{
			name: "ipv6 keyed by /64", hops: 1, remote: "10.0.1.5:4000",
			xff: []string{"2001:db8:1:2:aaaa:bbbb:cccc:dddd"}, want: "2001:db8:1:2::/64",
		},
		{name: "ipv6 remote with brackets", hops: 0, remote: "[2001:db8::1]:443", want: "2001:db8::/64"},
		{name: "ipv4-mapped ipv6", hops: 1, remote: "10.0.1.5:4000", xff: []string{"::ffff:203.0.113.7"}, want: "203.0.113.7"},
		{name: "unparsable remote", hops: 0, remote: "pipe", want: unknownAddr},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/me", nil)
			r.RemoteAddr = tt.remote
			for _, v := range tt.xff {
				r.Header.Add("X-Forwarded-For", v)
			}
			for k, v := range tt.extra {
				r.Header.Set(k, v)
			}
			if got := ClientAddr(r, tt.hops); got != tt.want {
				t.Errorf("ClientAddr = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestClientAddrContext(t *testing.T) {
	if got := ClientAddrFrom(context.Background()); got != unknownAddr {
		t.Errorf("empty context: %q", got)
	}
	ctx := WithClientAddr(context.Background(), "203.0.113.7")
	if got := ClientAddrFrom(ctx); got != "203.0.113.7" {
		t.Errorf("ClientAddrFrom = %q", got)
	}
}
