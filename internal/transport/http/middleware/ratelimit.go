package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arrowwhi/infrastructure/http/server/middlewares"

	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/pkg/ratelimit"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
)

// Политики лимитов. Числа — константы кода, не переменные окружения: их
// смысл описан в docs/ARCHITECTURE.md, и менять их стоит вместе с описанием.
const (
	PolicyUnauthenticated = "unauthenticated" // анонимные запросы к /api по адресу
	PolicyRegister        = "register"        // попытки регистрации по адресу
	PolicyGuestSession    = "guest_session"   // вход гостя по адресу
	PolicyLogin           = "login"           // неудачи входа: логин + адрес
	PolicyLoginAddress    = "login_address"   // неудачи входа: адрес (все логины)
	PolicyLoginAccount    = "login_account"   // неудачи входа: логин (все адреса)
	PolicyInviteCode      = "invite_code"     // неверные коды инвайтов по адресу
	PolicySendMessage     = "send_message"    // отправка сообщений пользователем
	PolicyReaction        = "reaction"        // реакции пользователя
	PolicyChatCreate      = "chat_create"     // создание чатов пользователем
	PolicyInviteCreate    = "invite_create"   // создание инвайтов пользователем
	PolicyUserWrite       = "user_write"      // любые изменяющие запросы пользователя
)

// rates — лимиты частоты (GCRA) по политикам.
var rates = map[string]ratelimit.Rate{
	PolicyUnauthenticated: {Count: 60, Per: time.Minute, Burst: 30},
	PolicyRegister:        {Count: 10, Per: time.Hour, Burst: 10},
	PolicyGuestSession:    {Count: 10, Per: time.Minute, Burst: 10},
	PolicySendMessage:     {Count: 30, Per: 10 * time.Second, Burst: 30},
	PolicyReaction:        {Count: 60, Per: time.Minute, Burst: 60},
	PolicyChatCreate:      {Count: 20, Per: 10 * time.Minute, Burst: 20},
	PolicyInviteCreate:    {Count: 20, Per: time.Hour, Burst: 20},
	PolicyUserWrite:       {Count: 120, Per: time.Minute, Burst: 120},
}

// userPolicies — политики с ключом по пользователю (меньшие хранилища).
var userPolicies = map[string]bool{
	PolicySendMessage: true, PolicyReaction: true, PolicyChatCreate: true,
	PolicyInviteCreate: true, PolicyUserWrite: true,
}

// penalties — счётчики неудач с нарастающей паузой.
var penalties = map[string]ratelimit.PenaltyPolicy{
	PolicyLogin:        {Threshold: 5, Window: time.Minute, Block: time.Minute, MaxBlock: 15 * time.Minute},
	PolicyLoginAddress: {Threshold: 30, Window: 15 * time.Minute, Block: 15 * time.Minute, MaxBlock: time.Hour},
	PolicyLoginAccount: {Threshold: 50, Window: time.Hour, Block: 15 * time.Minute, MaxBlock: time.Hour},
	PolicyInviteCode:   {Threshold: 10, Window: 10 * time.Minute, Block: 10 * time.Minute, MaxBlock: time.Hour},
}

// Знакомые адреса входа: удачный вход в логин с адреса за последние 30 дней.
const familiarTTL = 30 * 24 * time.Hour

// janitorInterval — как часто удалять отжившие записи лимитов.
const janitorInterval = time.Minute

// maxLoginKeyLen — логин длиннее (в байтах) в ключ не кладётся как есть, а
// заменяется SHA-256: ключи хранилища не растут от мусорного ввода.
const maxLoginKeyLen = 64

// OperationLimit — операция контракта и политика, которой она ограничена.
type OperationLimit struct {
	Operation
	Policy string
}

// UserOperationLimits — изменяющие операции с отдельным лимитом на
// пользователя (ключ — id пользователя). Сверх них любой POST/PUT/PATCH/DELETE
// пользователя ограничен общим потолком PolicyUserWrite. Тест сверяет
// операции с api/openapi.yaml.
var UserOperationLimits = []OperationLimit{
	{Operation{ID: "sendMessage", Method: http.MethodPost, Path: "/api/chats/{chat_id}/messages"}, PolicySendMessage},
	{Operation{ID: "setReaction", Method: http.MethodPut, Path: "/api/messages/{message_id}/reaction"}, PolicyReaction},
	{Operation{ID: "removeReaction", Method: http.MethodDelete, Path: "/api/messages/{message_id}/reaction"}, PolicyReaction},
	{Operation{ID: "openDirectChat", Method: http.MethodPost, Path: "/api/chats/direct"}, PolicyChatCreate},
	{Operation{ID: "createGroupChat", Method: http.MethodPost, Path: "/api/chats/group"}, PolicyChatCreate},
	{Operation{ID: "createInvite", Method: http.MethodPost, Path: "/api/invites"}, PolicyInviteCreate},
}

// AddressOperationLimits — публичные операции с лимитом на адрес клиента.
// Тест сверяет операции с api/openapi.yaml.
var AddressOperationLimits = []OperationLimit{
	{Operation{ID: "register", Method: http.MethodPost, Path: "/api/auth/register"}, PolicyRegister},
	{Operation{ID: "createGuestSession", Method: http.MethodPost, Path: "/api/guest/{token}/session"}, PolicyGuestSession},
}

// RateLimitedError — запрос отклонён лимитом частоты: обработчик возвращает
// её как ошибку, handler.ResponseErrorHandler отвечает 429 (WriteRateLimited).
type RateLimitedError struct {
	Policy     string
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("rate limited by %s for %s", e.Policy, e.RetryAfter)
}

// WriteRateLimited отвечает 429 rate_limited: заголовок Retry-After и поле
// retry_after — целые секунды с округлением вверх, не меньше 1.
func WriteRateLimited(w http.ResponseWriter, r *http.Request, retryAfter time.Duration) {
	secs := converter.RetryAfterSeconds(retryAfter)
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeBody(w, r, http.StatusTooManyRequests, converter.RateLimited(secs))
}

// RateLimitConfig — настройки лимитов.
type RateLimitConfig struct {
	// TrustedProxyHops — сколько доверенных прокси перед сервисом (ClientAddr).
	TrustedProxyHops int
	// MaxKeys — предел ключей в хранилищах по адресу и логину.
	MaxKeys int
	// MaxUserKeys — предел ключей в хранилищах по пользователю.
	MaxUserKeys int
	// Now — часы; nil — time.Now.
	Now func() time.Time
}

// RateLimits — лимиты частоты HTTP API: middleware Guard (адрес клиента,
// потолок анонимных запросов, лимиты публичных операций по адресу), PerUser
// (лимиты изменяющих операций пользователя), NotFound (неизвестные пути /api)
// и порт обработчиков входа и инвайтов (handler.AuthLimiter).
//
// nil *RateLimits — лимиты выключены (RATE_LIMIT_ENABLED=false): все методы
// пропускают запросы как есть.
type RateLimits struct {
	hops     int
	limiters map[string]*ratelimit.Limiter
	penalty  map[string]*ratelimit.Penalty
	familiar *ratelimit.Familiar

	stop     chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

// NewRateLimits создаёт хранилища всех политик и запускает уборку отживших
// записей (раз в минуту, до Close).
func NewRateLimits(cfg RateLimitConfig) (*RateLimits, error) {
	if cfg.TrustedProxyHops < 0 || cfg.MaxKeys <= 0 || cfg.MaxUserKeys <= 0 {
		return nil, errors.New("rate limits: hops must be >= 0, max keys must be positive")
	}
	l := &RateLimits{
		hops:     cfg.TrustedProxyHops,
		limiters: make(map[string]*ratelimit.Limiter, len(rates)),
		penalty:  make(map[string]*ratelimit.Penalty, len(penalties)),
	}
	opts := func(name string, maxKeys int) ratelimit.Options {
		return ratelimit.Options{Name: name, MaxKeys: maxKeys, Now: cfg.Now, OnFull: warnStoreFull}
	}
	sweepers := make([]ratelimit.Sweeper, 0, len(rates)+len(penalties)+1)
	for name, rate := range rates {
		maxKeys := cfg.MaxKeys
		if userPolicies[name] {
			maxKeys = cfg.MaxUserKeys
		}
		lim, err := ratelimit.NewLimiter(rate, opts(name, maxKeys))
		if err != nil {
			return nil, err
		}
		l.limiters[name] = lim
		sweepers = append(sweepers, lim)
	}
	for name, p := range penalties {
		pn, err := ratelimit.NewPenalty(p, opts(name, cfg.MaxKeys))
		if err != nil {
			return nil, err
		}
		l.penalty[name] = pn
		sweepers = append(sweepers, pn)
	}
	fam, err := ratelimit.NewFamiliar(familiarTTL, opts("login_familiar", cfg.MaxKeys))
	if err != nil {
		return nil, err
	}
	l.familiar = fam
	sweepers = append(sweepers, fam)

	l.stop, l.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(l.done)
		ratelimit.RunJanitor(l.stop, janitorInterval, sweepers...)
	}()
	return l, nil
}

// Close останавливает уборку. Подходит как хук остановки сервера.
func (l *RateLimits) Close(ctx context.Context) error {
	if l == nil {
		return nil
	}
	l.stopOnce.Do(func() { close(l.stop) })
	select {
	case <-l.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// warnStoreFull — хранилище политики переполнено, вытесняются записи.
func warnStoreFull(name string) {
	logger.Warn(context.Background()).Str("policy", name).Msg("ratelimit store full")
}

// --- middleware ---

// Guard — middleware группы API, первым до Origin и сессии:
//   - кладёт адрес клиента в контекст (ClientAddr, ClientAddrFrom);
//   - потолок анонимных запросов к /api на адрес (PolicyUnauthenticated):
//     публичные операции и запросы без cookie сессии и без Authorization
//     сверх лимита получают 429. Запрос с cookie или Authorization не
//     отклоняется никогда, даже поддельный: до проверки сессии их не
//     отличить, а отказ всем запросам с cookie запер бы вошедших друзей за
//     одним NAT со сканером. Его ответ 401 только списывается из лимита
//     адреса после ответа — это исчерпывает лимит анонимных запросов
//     сканера, а сам запрос стоит одного индексного запроса к базе;
//   - лимиты публичных операций по адресу (AddressOperationLimits).
func (l *RateLimits) Guard(next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr := ClientAddr(r, l.hops)
		r = r.WithContext(WithClientAddr(r.Context(), addr))

		anonymous := matches(r, PublicOperations) || !hasCredentials(r)
		if anonymous && !l.allow(w, r, PolicyUnauthenticated, addr) {
			return
		}
		if op, ok := findLimit(r, AddressOperationLimits); ok && !l.allow(w, r, op.Policy, addr) {
			return
		}
		if anonymous {
			next.ServeHTTP(w, r)
			return
		}

		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status == http.StatusUnauthorized {
			l.charge(r, PolicyUnauthenticated, addr)
		}
	})
}

// PerUser — middleware группы API после сессии: лимиты изменяющих операций
// пользователя (UserOperationLimits) и общий потолок PolicyUserWrite на любой
// POST/PUT/PATCH/DELETE. Ключ — id пользователя. Гость и публичные операции
// не ограничиваются здесь: гостю сейчас доступны только GET-операции
// (GuestOperations), а публичные операции ограничивает Guard по адресу. Когда
// появятся изменяющие гостевые операции, гостю нужен ключ по его id.
func (l *RateLimits) PerUser(next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFrom(r.Context())
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		key := strconv.FormatInt(u.ID, 10)
		if op, ok := findLimit(r, UserOperationLimits); ok && !l.allow(w, r, op.Policy, key) {
			return
		}
		if isUnsafeMethod(r.Method) && !l.allow(w, r, PolicyUserWrite, key) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// NotFound оборачивает ответ на неизвестный путь /api: такой запрос
// считается в потолок анонимных запросов (PolicyUnauthenticated) — сканеры
// перебирают адреса API. Считается любой такой запрос, даже с сессией:
// фронтенд неизвестные пути не вызывает.
func (l *RateLimits) NotFound(next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if l.allow(w, r, PolicyUnauthenticated, ClientAddr(r, l.hops)) {
			next.ServeHTTP(w, r)
		}
	})
}

// allow учитывает запрос в лимите политики; при отказе отвечает 429 и
// возвращает false.
func (l *RateLimits) allow(w http.ResponseWriter, r *http.Request, policy, key string) bool {
	d := l.limiters[policy].Allow(key)
	if d.Allowed {
		return true
	}
	if d.Started {
		logLimited(r.Context(), policy, d.RetryAfter)
	}
	WriteRateLimited(w, r, d.RetryAfter)
	return false
}

// charge учитывает уже выполненный запрос (ответ ушёл): отказ только пишется
// в лог и скажется на следующих запросах.
func (l *RateLimits) charge(r *http.Request, policy, key string) {
	if d := l.limiters[policy].Allow(key); !d.Allowed && d.Started {
		logLimited(r.Context(), policy, d.RetryAfter)
	}
}

// --- вход и инвайты (порт handler.AuthLimiter) ---

// BeginLogin начинает попытку входа — до проверки пароля (ключи — логин без
// учёта регистра и адрес клиента из контекста). Три счётчика неудач:
//   - логин + адрес (PolicyLogin);
//   - адрес по всем логинам (PolicyLoginAddress);
//   - логин со всех адресов (PolicyLoginAccount) — только для незнакомых
//     адресов: с адреса, с которого в этот логин входили за последние 30
//     дней, владелец входит и во время перебора с чужих адресов.
//
// Попытка сразу резервируется как неудача (ratelimit.Penalty.Reserve), и
// проверка с резервом атомарна: параллельная пачка входов не проходит
// проверку раньше, чем записана первая неудача, поэтому до bcrypt доходит не
// больше порога. Заблокирован — *RateLimitedError (429), ничего не учтено.
// Итог попытки сообщается ровно одним вызовом LoginAttempt: Failed,
// Succeeded или Abort.
func (l *RateLimits) BeginLogin(ctx context.Context, login string) (LoginAttempt, error) {
	if l == nil {
		return noAttempt{}, nil
	}
	a := &loginAttempt{l: l, ctx: ctx, addr: ClientAddrFrom(ctx), login: loginKey(login)}
	a.pairKey = pairKey(a.login, a.addr)

	a.pair = l.penalty[PolicyLogin].Reserve(a.pairKey)
	if !a.pair.Allowed {
		return nil, &RateLimitedError{Policy: PolicyLogin, RetryAfter: a.pair.RetryAfter}
	}
	a.address = l.penalty[PolicyLoginAddress].Reserve(a.addr)
	if !a.address.Allowed {
		a.Abort()
		return nil, &RateLimitedError{Policy: PolicyLoginAddress, RetryAfter: a.address.RetryAfter}
	}
	a.account = l.penalty[PolicyLoginAccount].Reserve(a.login)
	if !a.account.Allowed && !l.familiar.Known(a.login, a.addr) {
		a.Abort()
		return nil, &RateLimitedError{Policy: PolicyLoginAccount, RetryAfter: a.account.RetryAfter}
	}
	return a, nil
}

// LoginAttempt — начатая попытка входа (BeginLogin).
type LoginAttempt interface {
	// Failed — неверный логин или пароль (только invalid_credentials),
	// одинаково для существующих и несуществующих логинов: неудача остаётся
	// учтённой.
	Failed()
	// Succeeded — вход удался: счётчик «логин + адрес» сбрасывается, резервы
	// по адресу и логину снимаются (удачный вход их не обнуляет — иначе
	// перебор можно было бы разбавлять входами в свой аккаунт), адрес
	// запоминается как знакомый для логина.
	Succeeded()
	// Abort — попытка не состоялась (ошибка, не связанная с паролем):
	// резервы снимаются.
	Abort()
}

// loginAttempt — резервы трёх счётчиков одной попытки.
type loginAttempt struct {
	l                      *RateLimits
	ctx                    context.Context //nolint:containedctx // нужен только для лога итога попытки
	addr, login, pairKey   string
	pair, address, account ratelimit.Decision
}

func (a *loginAttempt) Failed() {
	for _, r := range []struct {
		policy string
		d      ratelimit.Decision
	}{{PolicyLogin, a.pair}, {PolicyLoginAddress, a.address}, {PolicyLoginAccount, a.account}} {
		if r.d.Started {
			logLimited(a.ctx, r.policy, r.d.RetryAfter)
		}
	}
}

func (a *loginAttempt) Succeeded() {
	a.l.penalty[PolicyLogin].Success(a.pairKey)
	a.l.penalty[PolicyLoginAddress].Release(a.addr, a.address)
	a.l.penalty[PolicyLoginAccount].Release(a.login, a.account)
	a.l.familiar.Remember(a.login, a.addr)
}

func (a *loginAttempt) Abort() {
	a.l.penalty[PolicyLogin].Release(a.pairKey, a.pair)
	a.l.penalty[PolicyLoginAddress].Release(a.addr, a.address)
	a.l.penalty[PolicyLoginAccount].Release(a.login, a.account)
}

// noAttempt — попытка без лимитов (лимиты выключены).
type noAttempt struct{}

func (noAttempt) Failed()    {}
func (noAttempt) Succeeded() {}
func (noAttempt) Abort()     {}

// InviteAllowed проверяет блокировку адреса за перебор кодов инвайтов
// (PolicyInviteCode) — до проверки кода в getInvitePreview и register.
func (l *RateLimits) InviteAllowed(ctx context.Context) error {
	if l == nil {
		return nil
	}
	if d := l.penalty[PolicyInviteCode].Check(ClientAddrFrom(ctx)); !d.Allowed {
		return &RateLimitedError{Policy: PolicyInviteCode, RetryAfter: d.RetryAfter}
	}
	return nil
}

// InviteFailed учитывает недействительный код инвайта.
func (l *RateLimits) InviteFailed(ctx context.Context) {
	if l == nil {
		return
	}
	l.fail(ctx, PolicyInviteCode, ClientAddrFrom(ctx))
}

// fail учитывает неудачу и пишет в лог начало блокировки.
func (l *RateLimits) fail(ctx context.Context, policy, key string) {
	if d := l.penalty[policy].Failure(key); d.Started {
		logLimited(ctx, policy, d.RetryAfter)
	}
}

// --- вспомогательное ---

// logLimited — одна запись при начале блокировки или первом отказе: политика,
// пауза и request_id. Ни логина, ни адреса, ни тела.
func logLimited(ctx context.Context, policy string, retryAfter time.Duration) {
	ev := logger.Warn(ctx).Str("policy", policy).Int("retry_after", converter.RetryAfterSeconds(retryAfter))
	if id, ok := ctx.Value(middlewares.RequestIDKey).(string); ok && id != "" {
		ev = ev.Str("request_id", id)
	}
	ev.Msg("rate limit triggered")
}

// loginKey — ключ логина: без крайних пробелов и без учёта регистра, как
// логин сравнивает контракт. Длинный ввод заменяется SHA-256.
func loginKey(login string) string {
	k := strings.ToLower(strings.TrimSpace(login))
	if len(k) > maxLoginKeyLen {
		sum := sha256.Sum256([]byte(k))
		return "#" + hex.EncodeToString(sum[:])
	}
	return k
}

// pairKey — ключ «логин + адрес» через нулевой байт. В адресе нулевого байта
// нет и он стоит последним, поэтому ключ однозначен при любом логине.
func pairKey(login, addr string) string { return login + "\x00" + addr }

// findLimit — лимит операции, в которую попал запрос (см. matches).
func findLimit(r *http.Request, limits []OperationLimit) (OperationLimit, bool) {
	for _, op := range limits {
		if matches(r, []Operation{op.Operation}) {
			return op, true
		}
	}
	return OperationLimit{}, false
}

// hasCredentials — в запросе есть cookie сессии или заголовок Authorization.
// Действительность проверяет Session; здесь важно только, анонимный ли запрос.
func hasCredentials(r *http.Request) bool {
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		return true
	}
	return r.Header.Get("Authorization") != ""
}

// statusWriter запоминает статус ответа.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap — для http.ResponseController.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
