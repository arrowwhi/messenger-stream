// Package ice выдаёт клиенту конфигурацию ICE для RTCPeerConnection: адреса
// STUN и TURN и временные учётные данные TURN (GET /api/calls/ice).
//
// Учётные данные — по схеме TURN REST API, которую coturn проверяет в режиме
// use-auth-secret: имя — «<unix-время истечения>:<id>», пароль —
// base64(HMAC-SHA1(секрет, имя)). Секрет общий с coturn и в браузер не
// попадает; coturn сам считает тот же HMAC и отказывает, если срок в имени
// прошёл. Состояния у сервиса нет: ни базы, ни памяти.
//
// Срок истечения округляется вверх до шага TTL/6 (при TTL 6 ч — до часа):
// exp = ⌈(now+TTL)/шаг⌉·шаг. Повторные запросы в пределах одного шага дают
// те же имя и пароль (учётные данные детерминированы: вкладки и повторы
// получают одно и то же), а у одного принципала одновременно действует не
// больше ⌈TTL/шаг⌉+1 разных имён. На квоты coturn округление не влияет:
// user-quota coturn считает по id — числовой префикс «<срок>:» он отрезает
// (get_real_username в userdb.c), — так что все имена одного принципала
// делят одну квоту. Клиенту возвращается фактический остаток срока exp−now
// в секундах — он лежит в [TTL, TTL+шаг).
//
// Идентификатор в имени — UserPrincipal (числовой id пользователя) или
// GuestPrincipal («g-<id гостя>»). Двоеточие в нём запрещено: по нему coturn
// отделяет срок от идентификатора.
//
// Без секрета (TURN не настроен) отдаются только адреса STUN — или пустой
// список, если их нет: звонки тогда работают лишь при прямой связности.
package ice

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // HMAC-SHA1 задан схемой TURN REST API (coturn use-auth-secret)
	"encoding/base64"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// stepsPerTTL — на сколько шагов округления делится TTL.
const stepsPerTTL = 6

// ErrInvalidPrincipal — пустой идентификатор или идентификатор с двоеточием.
var ErrInvalidPrincipal = errors.New("ice: invalid principal id")

// Config — адреса и секрет. Проверку формата адресов делает internal/config;
// здесь — только согласованность.
type Config struct {
	// STUNURLs — адреса stun:/stuns:; могут быть пустыми.
	STUNURLs []string
	// TURNURLs — адреса turn:/turns:; задаются вместе с Secret.
	TURNURLs []string
	// Secret — общий секрет с coturn (static-auth-secret); пусто — TURN выключен.
	Secret string
	// TTL — срок учётных данных TURN.
	TTL time.Duration
}

// Server — один элемент списка ICE (RTCIceServer).
type Server struct {
	URLs       []string
	Username   string
	Credential string
}

// Result — конфигурация ICE для клиента.
type Result struct {
	// Servers никогда не nil: в JSON — [], а не null.
	Servers []Server
	// TTLSeconds — сколько секунд действуют учётные данные (≥ 1).
	TTLSeconds int
}

// Service выдаёт конфигурацию ICE.
type Service struct {
	stun   []string
	turn   []string
	secret []byte
	ttl    int64 // секунды
	step   int64 // секунды
	now    func() time.Time
}

// NewService проверяет согласованность конфигурации и создаёт сервис.
func NewService(cfg Config) (*Service, error) {
	switch {
	case cfg.TTL < time.Second:
		return nil, errors.New("ice: TTL must be at least 1s")
	case cfg.Secret == "" && len(cfg.TURNURLs) > 0:
		return nil, errors.New("ice: TURN URLs require a secret")
	case cfg.Secret != "" && len(cfg.TURNURLs) == 0:
		return nil, errors.New("ice: a secret requires TURN URLs")
	}
	ttl := int64(cfg.TTL / time.Second)
	return &Service{
		stun:   slices.Clone(cfg.STUNURLs),
		turn:   slices.Clone(cfg.TURNURLs),
		secret: []byte(cfg.Secret),
		ttl:    ttl,
		step:   max(ttl/stepsPerTTL, 1),
		now:    time.Now,
	}, nil
}

// TURNEnabled сообщает, настроен ли TURN (задан секрет).
func (s *Service) TURNEnabled() bool { return len(s.secret) > 0 }

// UserPrincipal — идентификатор пользователя в имени TURN.
func UserPrincipal(id int64) string { return strconv.FormatInt(id, 10) }

// GuestPrincipal — идентификатор гостя в имени TURN: «g-<id>», чтобы не
// совпасть с числовым id пользователя.
func GuestPrincipal(id string) string { return "g-" + id }

// Servers собирает конфигурацию ICE для принципала (UserPrincipal или
// GuestPrincipal).
func (s *Service) Servers(principalID string) (Result, error) {
	if principalID == "" || strings.Contains(principalID, ":") {
		return Result{}, ErrInvalidPrincipal
	}

	servers := make([]Server, 0, 2)
	if len(s.stun) > 0 {
		servers = append(servers, Server{URLs: slices.Clone(s.stun)})
	}
	if !s.TURNEnabled() {
		return Result{Servers: servers, TTLSeconds: int(s.ttl)}, nil
	}

	now := s.now().Unix()
	exp := ceilTo(now+s.ttl, s.step)
	username := strconv.FormatInt(exp, 10) + ":" + principalID
	servers = append(servers, Server{
		URLs:       slices.Clone(s.turn),
		Username:   username,
		Credential: credential(s.secret, username),
	})
	return Result{Servers: servers, TTLSeconds: int(exp - now)}, nil
}

// ceilTo округляет v вверх до кратного step (v > 0, step > 0).
func ceilTo(v, step int64) int64 {
	return (v + step - 1) / step * step
}

// credential — base64(HMAC-SHA1(secret, username)), как считает coturn.
func credential(secret []byte, username string) string {
	mac := hmac.New(sha1.New, secret)
	mac.Write([]byte(username))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
