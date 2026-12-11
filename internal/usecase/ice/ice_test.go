package ice

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"
)

const testSecret = "test-secret-0123456789abcdef0123456789"

// Эталонные пароли посчитаны независимо от этого кода:
//
//	printf '%s' "1765476000:1" | openssl dgst -sha1 -hmac "$testSecret" -binary | base64
const (
	wantUserCredential  = "O9nHTJBM6ALh79WH0chTvsOcIrc="
	wantGuestCredential = "3ZeJ2BudlixqOGGQjSLdWyQHMW4="
)

var (
	stunURLs = []string{"stun:turn.example.com:3478"}
	turnURLs = []string{"turn:turn.example.com:3478?transport=udp", "turns:turn.example.com:5349?transport=tcp"}
	// 2025-12-11 11:30:00 UTC; +6 ч = 17:30, вверх до часа — 18:00 (1765476000).
	baseNow = time.Date(2025, 12, 11, 11, 30, 0, 0, time.UTC)
)

func newTestService(t *testing.T, cfg Config, now *time.Time) *Service {
	t.Helper()
	s, err := NewService(cfg)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	s.now = func() time.Time { return *now }
	return s
}

func turnConfig() Config {
	return Config{STUNURLs: stunURLs, TURNURLs: turnURLs, Secret: testSecret, TTL: 6 * time.Hour}
}

func TestServers_TURNCredentialsMatchReference(t *testing.T) {
	now := baseNow
	s := newTestService(t, turnConfig(), &now)

	res, err := s.Servers(UserPrincipal(1))
	if err != nil {
		t.Fatal(err)
	}
	want := Result{
		Servers: []Server{
			{URLs: stunURLs},
			{URLs: turnURLs, Username: "1765476000:1", Credential: wantUserCredential},
		},
		TTLSeconds: 6*3600 + 30*60,
	}
	if !reflect.DeepEqual(res, want) {
		t.Fatalf("Servers = %+v\nwant %+v", res, want)
	}

	res, err = s.Servers(GuestPrincipal("guest42"))
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Servers[1]; got.Username != "1765476000:g-guest42" || got.Credential != wantGuestCredential {
		t.Errorf("guest server = %+v", got)
	}
}

func TestServers_ExpiryRounding(t *testing.T) {
	now := baseNow
	s := newTestService(t, turnConfig(), &now)
	get := func(at time.Time) (string, int) {
		t.Helper()
		now = at
		res, err := s.Servers("1")
		if err != nil {
			t.Fatal(err)
		}
		return res.Servers[1].Username, res.TTLSeconds
	}

	// Ровно на границе шага: now+TTL = 18:00, округлять некуда.
	name, ttl := get(time.Date(2025, 12, 11, 12, 0, 0, 0, time.UTC))
	if name != "1765476000:1" || ttl != 6*3600 {
		t.Errorf("at 12:00: %q ttl %d", name, ttl)
	}
	// Внутри шага (12:00:01 … 12:59:59 → 19:00) — одно и то же имя.
	first, ttl1 := get(time.Date(2025, 12, 11, 12, 0, 1, 0, time.UTC))
	last, ttl2 := get(time.Date(2025, 12, 11, 12, 59, 59, 0, time.UTC))
	if first != "1765479600:1" || last != first {
		t.Errorf("inside one step: %q and %q, want both 1765479600:1", first, last)
	}
	if ttl1 != 7*3600-1 || ttl2 != 6*3600+1 {
		t.Errorf("ttl inside step: %d, %d", ttl1, ttl2)
	}
	// Дробные секунды не влияют: срок считается от целой секунды.
	if name, _ := get(time.Date(2025, 12, 11, 12, 0, 0, 999_000_000, time.UTC)); name != "1765476000:1" {
		t.Errorf("fractional second: %q", name)
	}
	// Следующий шаг — новое имя и новый пароль.
	now = time.Date(2025, 12, 11, 13, 0, 1, 0, time.UTC)
	res, err := s.Servers("1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Servers[1].Username != "1765483200:1" || res.Servers[1].Credential == wantUserCredential {
		t.Errorf("next step: %+v", res.Servers[1])
	}

	// Малый TTL: шаг TTL/6 = 100 с.
	now = time.Unix(1_000_050, 0)
	s = newTestService(t, Config{TURNURLs: turnURLs, Secret: testSecret, TTL: 10 * time.Minute}, &now)
	res, err = s.Servers("7")
	if err != nil {
		t.Fatal(err)
	}
	if res.Servers[0].Username != "1000700:7" || res.TTLSeconds != 650 {
		t.Errorf("10m TTL: %+v ttl %d", res.Servers[0], res.TTLSeconds)
	}
}

func TestServers_WithoutTURN(t *testing.T) {
	now := baseNow
	s := newTestService(t, Config{STUNURLs: stunURLs, TTL: 6 * time.Hour}, &now)
	if s.TURNEnabled() {
		t.Error("TURNEnabled without secret")
	}
	res, err := s.Servers("1")
	if err != nil {
		t.Fatal(err)
	}
	want := Result{Servers: []Server{{URLs: stunURLs}}, TTLSeconds: 6 * 3600}
	if !reflect.DeepEqual(res, want) {
		t.Errorf("STUN only = %+v", res)
	}

	s = newTestService(t, Config{TTL: 6 * time.Hour}, &now)
	res, err = s.Servers("1")
	if err != nil {
		t.Fatal(err)
	}
	if res.Servers == nil || len(res.Servers) != 0 || res.TTLSeconds != 6*3600 {
		t.Errorf("empty config = %+v", res)
	}
	if b, _ := json.Marshal(res.Servers); string(b) != "[]" {
		t.Errorf("servers JSON = %s, want []", b)
	}

	// TURN без STUN — один элемент.
	s = newTestService(t, Config{TURNURLs: turnURLs, Secret: testSecret, TTL: 6 * time.Hour}, &now)
	if res, _ := s.Servers("1"); len(res.Servers) != 1 || res.Servers[0].Username == "" {
		t.Errorf("TURN only = %+v", res)
	}
}

func TestServers_InvalidPrincipal(t *testing.T) {
	now := baseNow
	s := newTestService(t, turnConfig(), &now)
	for _, id := range []string{"", "1:2", GuestPrincipal("a:b"), ":"} {
		if _, err := s.Servers(id); !errors.Is(err, ErrInvalidPrincipal) {
			t.Errorf("Servers(%q) err = %v, want ErrInvalidPrincipal", id, err)
		}
	}
}

func TestServers_ResultIsACopy(t *testing.T) {
	now := baseNow
	s := newTestService(t, turnConfig(), &now)
	res, _ := s.Servers("1")
	res.Servers[0].URLs[0] = "stun:evil.example.com"
	if res, _ := s.Servers("1"); res.Servers[0].URLs[0] != stunURLs[0] {
		t.Error("caller mutated service URLs")
	}
}

func TestNewService_Validation(t *testing.T) {
	for name, cfg := range map[string]Config{
		"zero ttl":        {TTL: 0},
		"urls w/o secret": {TURNURLs: turnURLs, TTL: time.Hour},
		"secret w/o urls": {Secret: testSecret, TTL: time.Hour},
		"sub-second ttl":  {TTL: time.Millisecond},
	} {
		if _, err := NewService(cfg); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	if s, err := NewService(turnConfig()); err != nil || !s.TURNEnabled() {
		t.Errorf("valid config: %v", err)
	}
}
