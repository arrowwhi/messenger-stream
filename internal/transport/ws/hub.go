package ws

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// Значения HubConfig по умолчанию.
const (
	DefaultMaxFrameBytes    = 64 << 10
	DefaultRateLimit        = 20
	DefaultRateBurst        = 60
	DefaultStrikeLimit      = 20
	DefaultStrikeWindow     = 10 * time.Second
	DefaultTypingInterval   = time.Second
	DefaultSignalRateLimit  = 50
	DefaultSignalRateBurst  = 200
	DefaultMaxConns         = 512
	DefaultMaxConnsPerUser  = 8
	DefaultMaxPendingGuests = 32
	DefaultQueueFrames      = 64
	DefaultQueueBytes       = 256 << 10
	DefaultWriteTimeout     = 10 * time.Second
	DefaultCommandTimeout   = 5 * time.Second
	DefaultCloseGrace       = 2 * time.Second

	DefaultSessionCheckInterval = 5 * time.Minute
	DefaultSessionCheckBatch    = 500
	DefaultSessionCheckTimeout  = 10 * time.Second
)

// Причины закрытия (видны клиенту в кадре закрытия, техническое поле).
const (
	reasonShutdown     = "server is shutting down"
	reasonIdle         = "idle timeout"
	reasonOverflow     = "outgoing queue overflow"
	reasonRateLimited  = "too many commands"
	reasonUnauthorized = "unauthorized"
	reasonAuthTimeout  = "guest.auth timeout"
	reasonReplaced     = "replaced by another connection"
	reasonSession      = "session closed"
	reasonGuestGone    = "guest session ended"
	reasonInternal     = "internal error"
)

// HubConfig — лимиты и таймауты хаба; нулевые поля — значения по умолчанию.
// Переменных окружения для них нет: тесты задают короткие значения.
type HubConfig struct {
	// MaxFrameBytes — предельный размер входящего кадра; больше — закрытие 1009.
	MaxFrameBytes int64
	// RateLimit и RateBurst — token bucket кадров от клиента (в секунду и
	// всплеск). Сверх него — error rate_limited, кадр отброшен.
	RateLimit float64
	RateBurst int
	// StrikeLimit отказов по частоте за StrikeWindow — закрытие 4429.
	StrikeLimit  int
	StrikeWindow time.Duration
	// SignalRateLimit и SignalRateBurst — свой token bucket call.signal на
	// соединение (RegisterCalls): установка mesh-соединений шлёт пачку SDP и
	// ICE-кандидатов, которая не должна упираться в общий лимит.
	SignalRateLimit float64
	SignalRateBurst int
	// TypingInterval — typing рассылается не чаще раза в этот срок на пару
	// (соединение, чат); чаще — ack без рассылки.
	TypingInterval time.Duration
	// MaxConns — соединений всего вместе с гостями (сверх — 503 до апгрейда);
	// MaxConnsPerUser — на пользователя (429); MaxPendingGuests — гостей,
	// ещё не приславших guest.auth (503).
	MaxConns         int
	MaxConnsPerUser  int
	MaxPendingGuests int
	// QueueFrames и QueueBytes — очередь исходящих одного соединения; при
	// переполнении закрывается только это соединение (1008).
	QueueFrames int
	QueueBytes  int
	// IdleTimeout — тишина от клиента, после которой соединение закрывается
	// (1008); AuthTimeout — срок guest.auth (4408).
	IdleTimeout time.Duration
	AuthTimeout time.Duration
	// WriteTimeout — запись одного кадра в сокет; не успели — разрыв.
	WriteTimeout time.Duration
	// CommandTimeout — срок обработчика одной команды.
	CommandTimeout time.Duration
	// CloseGrace — сколько ждать рукопожатия закрытия, прежде чем разорвать
	// соединение принудительно.
	CloseGrace time.Duration
	// SessionCheckInterval — как часто сверять сессии живых соединений с
	// хранилищем (RunSessionCheck); SessionCheckBatch — id сессий в одном
	// запросе; SessionCheckTimeout — срок одного запроса.
	SessionCheckInterval time.Duration
	SessionCheckBatch    int
	SessionCheckTimeout  time.Duration
}

func (c HubConfig) withDefaults() HubConfig {
	setDefault(&c.MaxFrameBytes, DefaultMaxFrameBytes)
	setDefault(&c.RateLimit, DefaultRateLimit)
	setDefault(&c.RateBurst, DefaultRateBurst)
	setDefault(&c.StrikeLimit, DefaultStrikeLimit)
	setDefault(&c.StrikeWindow, DefaultStrikeWindow)
	setDefault(&c.TypingInterval, DefaultTypingInterval)
	setDefault(&c.SignalRateLimit, DefaultSignalRateLimit)
	setDefault(&c.SignalRateBurst, DefaultSignalRateBurst)
	setDefault(&c.MaxConns, DefaultMaxConns)
	setDefault(&c.MaxConnsPerUser, DefaultMaxConnsPerUser)
	setDefault(&c.MaxPendingGuests, DefaultMaxPendingGuests)
	setDefault(&c.QueueFrames, DefaultQueueFrames)
	setDefault(&c.QueueBytes, DefaultQueueBytes)
	setDefault(&c.IdleTimeout, dto.IdleTimeout)
	setDefault(&c.AuthTimeout, dto.AuthTimeout)
	setDefault(&c.WriteTimeout, DefaultWriteTimeout)
	setDefault(&c.CommandTimeout, DefaultCommandTimeout)
	setDefault(&c.CloseGrace, DefaultCloseGrace)
	setDefault(&c.SessionCheckInterval, DefaultSessionCheckInterval)
	setDefault(&c.SessionCheckBatch, DefaultSessionCheckBatch)
	setDefault(&c.SessionCheckTimeout, DefaultSessionCheckTimeout)
	return c
}

func setDefault[T int | int64 | float64 | time.Duration](v *T, def T) {
	if *v <= 0 {
		*v = def
	}
}

// Deps — зависимости хаба. Auth и Members обязательны; Guests и Ready до
// этапов звонков и гостей можно не задавать — работают заглушки. Без Sessions
// сессии живых соединений не перепроверяются (RunSessionCheck сразу выходит).
type Deps struct {
	Auth     Authenticator
	Members  MemberStore
	Guests   GuestAuthenticator
	Ready    ReadyProvider
	Sessions SessionChecker
	// Cookies выставляет продлённую cookie сессии в ответе на апгрейд.
	Cookies middleware.Cookies
	// PublicURL — внешний адрес сервиса (PUBLIC_URL) для полной гостевой
	// ссылки в call.state; пусто — ссылка относительная.
	PublicURL string
}

// handlerEntry — зарегистрированный обработчик команды.
type handlerEntry struct {
	fn         HandlerFunc
	allowGuest bool
	// rate и burst > 0 — свой лимит частоты команды вместо общего.
	rate  float64
	burst int
}

// Hub — WebSocket-хаб: принимает соединения /ws и /ws/guest, держит реестр
// «пользователь → соединения», разбирает команды и рассылает события
// (реализует realtime.Publisher).
//
// Захваченные (hijacked) соединения http.Server не отслеживает, поэтому хаб
// сам ведёт их учёт, а Shutdown регистрируется хуком остановки сервера.
//
// Origin хаб не проверяет (проверка библиотеки выключена): маршруты /ws и
// /ws/guest обёрнуты middleware.RequireOrigin, который отвечает 403 до апгрейда.
type Hub struct {
	cfg      HubConfig
	auth     Authenticator
	members  MemberStore
	guests   GuestAuthenticator
	ready    ReadyProvider
	sessions SessionChecker
	cookies  middleware.Cookies

	// handlers, connect и disconnect заполняются до первого подключения и
	// дальше только читаются.
	handlers   map[dto.Type]handlerEntry
	connect    []func(ctx context.Context, c Client)
	disconnect []func(ctx context.Context, c Client)
	started    atomic.Bool

	nextID atomic.Uint64
	// wg — обработчики HTTP, принятые до апгрейда (Shutdown их ждёт).
	wg sync.WaitGroup

	// shutdownGrace — срок рукопожатия закрытия после начала остановки (0 —
	// остановки нет). Атомарный, чтобы путь закрытия соединения (enqueue →
	// closeWith) никогда не брал мьютекс реестра.
	shutdownGrace atomic.Int64

	// mu защищает реестр. Правило: под mu не вызывается ничего, что берёт mu
	// снова, мьютекс соединения или пишет в сокет, — только чтение и правка
	// карт; списки соединений собираются под mu, действия над ними — после.
	mu       sync.RWMutex
	closed   bool // идёт остановка: новые подключения — 503
	total    int  // занятые места (все принятые обработчики после проверки сессии)
	perUser  map[int64]int
	pendingG int // гости до guest.auth
	conns    map[realtime.ConnID]*conn
	byUser   map[int64][]*conn
	byPeer   map[call.PeerID]*conn // гости: одно соединение на место
	// pending — принятые, но ещё не зарегистрированные соединения (гость до
	// guest.auth, отказ 4401): их тоже закрывает Shutdown.
	pending map[*conn]struct{}

	// closedSessions — недавно закрытые CloseSession сессии: соединение,
	// прошедшее Authenticate до выхода, но не успевшее зарегистрироваться,
	// получает 4401 при регистрации.
	closedSessions map[int64]time.Time

	pongFrame []byte
	// event переводит доменное событие в кадр (converter.Event; тесты
	// подменяют, пока у конвертера нет веток).
	event func(realtime.Event) (dto.Type, any, error)
}

var _ realtime.Publisher = (*Hub)(nil)

// NewHub создаёт хаб и регистрирует встроенные команды ping и typing.
func NewHub(deps Deps, cfg HubConfig) (*Hub, error) {
	if deps.Auth == nil || deps.Members == nil {
		return nil, errors.New("ws: hub needs Auth and Members")
	}
	if deps.Guests == nil {
		deps.Guests = noGuests{}
	}
	if deps.Ready == nil {
		deps.Ready = noReady{}
	}
	pong, err := dto.Encode(dto.TypePong, dto.EmptyPayload{})
	if err != nil {
		return nil, err
	}
	h := &Hub{
		cfg:      cfg.withDefaults(),
		auth:     deps.Auth,
		members:  deps.Members,
		guests:   deps.Guests,
		ready:    deps.Ready,
		sessions: deps.Sessions,
		cookies:  deps.Cookies,
		handlers: make(map[dto.Type]handlerEntry),
		perUser:  make(map[int64]int),
		conns:    make(map[realtime.ConnID]*conn),
		byUser:   make(map[int64][]*conn),
		byPeer:   make(map[call.PeerID]*conn),
		pending:  make(map[*conn]struct{}),

		closedSessions: make(map[int64]time.Time),
		pongFrame:      pong,
		event:          converter.Events{PublicURL: deps.PublicURL}.Event,
	}
	h.Handle(dto.TypePing, h.handlePing, AllowGuest())
	h.Handle(dto.TypeTyping, h.handleTyping)
	return h, nil
}

// HandleOption — настройка регистрации команды.
type HandleOption func(*handlerEntry)

// AllowGuest разрешает команду гостю (по умолчанию гостю — forbidden).
func AllowGuest() HandleOption {
	return func(e *handlerEntry) { e.allowGuest = true }
}

// OwnRateLimit — у команды свой token bucket на соединение (rate в секунду,
// всплеск burst) вместо общего лимита кадров: её поток не вытесняет
// остальные команды и не упирается в общий лимит. Отказы считаются в общую
// серию до 4429. rate или burst ≤ 0 — общий лимит.
func OwnRateLimit(rate float64, burst int) HandleOption {
	return func(e *handlerEntry) {
		if rate > 0 && burst > 0 {
			e.rate, e.burst = rate, burst
		}
	}
}

// Handle регистрирует обработчик команды t. Вызывается до первого
// подключения; повторная регистрация того же типа или регистрация после
// старта — ошибка программы (panic).
func (h *Hub) Handle(t dto.Type, fn HandlerFunc, opts ...HandleOption) {
	if h.started.Load() {
		panic("ws: Handle after the hub started serving")
	}
	if _, dup := h.handlers[t]; dup {
		panic("ws: duplicate handler for " + string(t))
	}
	e := handlerEntry{fn: fn}
	for _, o := range opts {
		o(&e)
	}
	h.handlers[t] = e
}

// OnConnect добавляет функцию, которую хаб вызывает после регистрации
// соединения пользователя (не гостя) — в горутине соединения, до ready.
// Кадры, поставленные ею в очередь соединения, уйдут после ready. Функция не
// должна блокироваться (долгую работу — в свою горутину). Для каждого
// соединения, для которого вызвана OnConnect, позже вызывается и
// OnDisconnect. Регистрируется до первого подключения.
func (h *Hub) OnConnect(fn func(ctx context.Context, c Client)) {
	if h.started.Load() {
		panic("ws: OnConnect after the hub started serving")
	}
	h.connect = append(h.connect, fn)
}

// OnDisconnect добавляет функцию, которую хаб вызывает после удаления
// соединения из реестра (в горутине соединения, до записи об отключении).
// Регистрируется до первого подключения.
func (h *Hub) OnDisconnect(fn func(ctx context.Context, c Client)) {
	if h.started.Load() {
		panic("ws: OnDisconnect after the hub started serving")
	}
	h.disconnect = append(h.disconnect, fn)
}

// CloseConn закрывает соединение с кодом и причиной; нет такого — ничего.
func (h *Hub) CloseConn(id realtime.ConnID, code int, reason string) {
	if c := h.lookup(id); c != nil {
		c.closeWith(websocket.StatusCode(code), reason, h.closeGrace())
	}
}

// Недавно закрытые сессии помнятся closedSessionTTL (окно между
// Authenticate и регистрацией — миллисекунды), не больше maxClosedSessions.
const (
	closedSessionTTL  = 30 * time.Second
	maxClosedSessions = 1024
)

// CloseSession закрывает все соединения сессии кодом 4401 (выход из
// аккаунта). Соединения других сессий пользователя остаются. Соединение этой
// сессии, которое ещё не зарегистрировалось, получит 4401 при регистрации.
func (h *Hub) CloseSession(sessionID int64) {
	now := time.Now()
	h.mu.Lock()
	h.rememberClosedSession(sessionID, now)
	var list []*conn
	for _, c := range h.conns {
		if c.client.Guest == nil && c.client.SessionID == sessionID {
			list = append(list, c)
		}
	}
	h.mu.Unlock()
	for _, c := range list {
		c.closeWith(dto.CloseUnauthorized, reasonSession, h.closeGrace())
	}
}

// Shutdown — хук остановки сервера. Новые подключения после вызова получают
// 503. Срок остановки соединений grace — не больше половины оставшегося
// срока ctx и не больше CloseGrace. Сначала очередям исходящих даётся
// best-effort дренаж — до половины grace, пока писатели не отправят уже
// поставленные кадры (так доходят call.ended и message.new, поставленные
// хуком сигнализации перед остановкой хаба); медленное соединение дренаж не
// затягивает дольше этого срока, недоставленное сбрасывается. Затем всем
// уходит кадр закрытия 1001, на рукопожатие — остаток grace, потом контексты
// соединений отменяются (сокеты рвутся), и Shutdown ждёт выхода
// обработчиков. Если и этого не случилось до конца ctx — ошибка.
func (h *Hub) Shutdown(ctx context.Context) error {
	grace := h.cfg.CloseGrace
	if dl, ok := ctx.Deadline(); ok {
		grace = min(grace, time.Until(dl)/2)
	}
	start := time.Now()

	h.shutdownGrace.Store(int64(max(grace, time.Nanosecond)))
	h.mu.Lock()
	h.closed = true
	all := make([]*conn, 0, len(h.conns)+len(h.pending))
	for _, c := range h.conns {
		all = append(all, c)
	}
	for c := range h.pending {
		all = append(all, c)
	}
	h.mu.Unlock()

	drainQueues(ctx, all, grace/2)
	rest := max(grace-time.Since(start), time.Nanosecond)
	h.shutdownGrace.Store(int64(rest))
	for _, c := range all {
		c.closeWith(websocket.StatusGoingAway, reasonShutdown, rest)
	}

	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		for _, c := range all {
			c.cancel(errForced)
		}
		return fmt.Errorf("ws: connections did not close in time: %w", ctx.Err())
	}
}

// drainPoll — шаг проверки очередей при дренаже перед остановкой.
const drainPoll = 10 * time.Millisecond

// drainQueues ждёт, пока очереди исходящих conns опустеют, но не дольше
// limit и не после отмены ctx. Одна горутина и один тикер на весь дренаж.
func drainQueues(ctx context.Context, conns []*conn, limit time.Duration) {
	if limit <= 0 {
		return
	}
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	tick := time.NewTicker(drainPoll)
	defer tick.Stop()
	for {
		busy := false
		for _, c := range conns {
			if c.queueLen() > 0 {
				busy = true
				break
			}
		}
		if !busy {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			return
		case <-tick.C:
		}
	}
}

// closeGrace — срок рукопожатия закрытия: при остановке — тот, что выбрал
// Shutdown. Мьютекс реестра не берёт: вызывается в том числе из enqueue.
func (h *Hub) closeGrace() time.Duration {
	if g := h.shutdownGrace.Load(); g > 0 {
		return time.Duration(g)
	}
	return h.cfg.CloseGrace
}

// rememberClosedSession запоминает закрытую сессию (под h.mu), выбрасывая
// устаревшие записи и, если их всё равно слишком много, произвольные.
func (h *Hub) rememberClosedSession(id int64, now time.Time) {
	if len(h.closedSessions) >= maxClosedSessions {
		for sid, at := range h.closedSessions {
			if now.Sub(at) >= closedSessionTTL {
				delete(h.closedSessions, sid)
			}
		}
		for sid := range h.closedSessions {
			if len(h.closedSessions) < maxClosedSessions {
				break
			}
			delete(h.closedSessions, sid)
		}
	}
	h.closedSessions[id] = now
}

// sessionClosed — сессию недавно закрыли (под h.mu).
func (h *Hub) sessionClosed(id int64, now time.Time) bool {
	at, ok := h.closedSessions[id]
	return ok && now.Sub(at) < closedSessionTTL
}

// --- допуск до апгрейда ---

// enter учитывает обработчик в wg, если хаб не останавливается. Проверка и
// wg.Add — под одним мьютексом с Shutdown: он либо дождётся обработчика,
// либо обработчик увидит closed.
func (h *Hub) enter() bool {
	h.started.Store(true)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.wg.Add(1)
	return true
}

// slotKind — какое место занимает соединение.
type slotKind int

const (
	slotAnon  slotKind = iota // отказ после апгрейда (4401)
	slotUser                  // пользователь
	slotGuest                 // гость до guest.auth
)

// reserve занимает место до апгрейда. 0 — можно; иначе HTTP-статус отказа.
func (h *Hub) reserve(kind slotKind, userID int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.closed:
		return http.StatusServiceUnavailable
	case h.total >= h.cfg.MaxConns:
		return http.StatusServiceUnavailable
	case kind == slotUser && h.perUser[userID] >= h.cfg.MaxConnsPerUser:
		return http.StatusTooManyRequests
	case kind == slotGuest && h.pendingG >= h.cfg.MaxPendingGuests:
		return http.StatusServiceUnavailable
	}
	h.total++
	switch kind {
	case slotUser:
		h.perUser[userID]++
	case slotGuest:
		h.pendingG++
	}
	return 0
}

// release освобождает место, занятое reserve.
func (h *Hub) release(kind slotKind, userID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.total--
	switch kind {
	case slotUser:
		if h.perUser[userID]--; h.perUser[userID] <= 0 {
			delete(h.perUser, userID)
		}
	case slotGuest:
		h.pendingG--
	}
}

// --- реестр ---

func (h *Hub) newConnID() realtime.ConnID {
	return realtime.ConnID("c" + strconv.FormatUint(h.nextID.Add(1), 36))
}

// track кладёт принятое соединение в pending; false — идёт остановка.
func (h *Hub) track(c *conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.pending[c] = struct{}{}
	return true
}

// untrack убирает соединение из pending.
func (h *Hub) untrack(c *conn) {
	h.mu.Lock()
	delete(h.pending, c)
	h.mu.Unlock()
}

// register переводит соединение из pending в реестр. Гость вытесняет
// прежнее соединение того же места (4409). Отказ — код закрытия: 1001 —
// идёт остановка, 4401 — сессию только что закрыли (выход из аккаунта).
// client соединения к этому моменту заполнен и дальше не меняется.
func (h *Hub) register(c *conn) websocket.StatusCode {
	now := time.Now()
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return websocket.StatusGoingAway
	}
	if c.client.Guest == nil && h.sessionClosed(c.client.SessionID, now) {
		h.mu.Unlock()
		return dto.CloseUnauthorized
	}
	delete(h.pending, c)
	h.conns[c.id] = c
	var evicted *conn
	if g := c.client.Guest; g != nil {
		evicted = h.byPeer[g.Peer.ID]
		h.byPeer[g.Peer.ID] = c
	} else {
		h.byUser[c.client.UserID] = append(h.byUser[c.client.UserID], c)
	}
	h.mu.Unlock()

	if evicted != nil {
		// Как и при погасшей сессии — после очереди и ответа на текущую
		// команду: вытесненная вкладка, которая как раз выходит, получит
		// свой ack на call.leave.
		evicted.expel(dto.CloseReplaced)
	}
	return 0
}

// unregister убирает соединение из реестра.
func (h *Hub) unregister(c *conn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.conns, c.id)
	if g := c.client.Guest; g != nil {
		if h.byPeer[g.Peer.ID] == c {
			delete(h.byPeer, g.Peer.ID)
		}
		return
	}
	list := h.byUser[c.client.UserID]
	for i, x := range list {
		if x == c {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(h.byUser, c.client.UserID)
	} else {
		h.byUser[c.client.UserID] = list
	}
}

// lookup — зарегистрированное соединение по id.
func (h *Hub) lookup(id realtime.ConnID) *conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.conns[id]
}

// --- рассылка (realtime.Publisher) ---

// ToUser ставит событие в очереди всех соединений пользователя.
func (h *Hub) ToUser(ctx context.Context, userID int64, e realtime.Event) {
	if frame, ok := h.encodeEvent(ctx, e); ok {
		h.sendUsers([]int64{userID}, frame)
	}
}

// ToUserExcept ставит событие в очереди всех соединений пользователя, кроме
// except.
func (h *Hub) ToUserExcept(ctx context.Context, userID int64, except realtime.ConnID, e realtime.Event) {
	frame, ok := h.encodeEvent(ctx, e)
	if !ok {
		return
	}
	h.mu.RLock()
	var list []*conn
	for _, c := range h.byUser[userID] {
		if c.id != except {
			list = append(list, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range list {
		c.enqueue(frame)
	}
}

// ToUsers — всем соединениям каждого пользователя; кадр кодируется один раз.
func (h *Hub) ToUsers(ctx context.Context, userIDs []int64, e realtime.Event) {
	if len(userIDs) == 0 {
		return
	}
	if frame, ok := h.encodeEvent(ctx, e); ok {
		h.sendUsers(userIDs, frame)
	}
}

// ToConn — одному соединению.
func (h *Hub) ToConn(ctx context.Context, id realtime.ConnID, e realtime.Event) {
	if frame, ok := h.encodeEvent(ctx, e); ok {
		h.sendConns([]realtime.ConnID{id}, frame)
	}
}

// OfferConn — кадр одному соединению, только если в его очереди остаётся
// запас (realtime.Offerer): иначе false, кадр не поставлен. Соединения нет —
// true (кадр теряется, как в ToConn). Нужен для call.signal: всплеск
// сигналов одного отправителя не переполняет очередь адресата.
func (h *Hub) OfferConn(ctx context.Context, id realtime.ConnID, e realtime.Event) bool {
	c := h.lookup(id)
	if c == nil {
		return true
	}
	frame, ok := h.encodeEvent(ctx, e)
	if !ok {
		return true
	}
	return c.offer(frame)
}

// ToConns — перечисленным соединениям; кадр кодируется один раз.
func (h *Hub) ToConns(ctx context.Context, ids []realtime.ConnID, e realtime.Event) {
	if len(ids) == 0 {
		return
	}
	if frame, ok := h.encodeEvent(ctx, e); ok {
		h.sendConns(ids, frame)
	}
}

// encodeEvent переводит событие в кадр. Событие без кадра в протоколе —
// ошибка программы: пишется в лог, кадр не отправляется.
func (h *Hub) encodeEvent(ctx context.Context, e realtime.Event) ([]byte, bool) {
	t, payload, err := h.event(e)
	if err == nil {
		var frame []byte
		if frame, err = dto.Encode(t, payload); err == nil {
			return frame, true
		}
	}
	logger.Error(ctx).Err(err).Str("event", fmt.Sprintf("%T", e)).Msg("ws event not sent")
	return nil, false
}

// sendUsers ставит готовый кадр в очереди соединений пользователей.
// Список собирается под мьютексом реестра, постановка (неблокирующая, может
// закрыть переполненное соединение) — уже без него.
func (h *Hub) sendUsers(userIDs []int64, frame []byte) {
	h.mu.RLock()
	var list []*conn
	for _, id := range userIDs {
		list = append(list, h.byUser[id]...)
	}
	h.mu.RUnlock()
	for _, c := range list {
		c.enqueue(frame)
	}
}

// sendConns ставит готовый кадр в очереди перечисленных соединений.
func (h *Hub) sendConns(ids []realtime.ConnID, frame []byte) {
	h.mu.RLock()
	list := make([]*conn, 0, len(ids))
	for _, id := range ids {
		if c := h.conns[id]; c != nil {
			list = append(list, c)
		}
	}
	h.mu.RUnlock()
	for _, c := range list {
		c.enqueue(frame)
	}
}
