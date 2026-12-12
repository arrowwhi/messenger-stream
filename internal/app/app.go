// Package app собирает зависимости вручную и запускает сервис.
//
// Порядок: конфиг → логгер → пул PostgreSQL → миграции → проверки здоровья →
// репозитории и usecase (auth) с фоновой чисткой сессий → комнаты звонков и
// гостевые токены в памяти (с фоновой уборкой токенов) → хаб WebSocket →
// присутствие (хуки хаба) → usecase chat, call и guest (события публикует хаб;
// команды звонков и общий таймер уборки) → лимиты частоты → HTTP-сервер и маршруты.
// Остановка: сервер инфраструктуры ловит SIGINT/SIGTERM, дожидается текущих
// запросов, затем хуками закрывает комнаты звонков (call.ended, call_ended в
// чаты, не дольше 3 с), WebSocket-соединения, останавливает присутствие (пишет
// last_seen_at) и уборку лимитов (всё в пределах SHUTDOWN_TIMEOUT); после этого
// останавливаются фоновые задачи и закрывается пул.
// Новые зависимости (репозитории, usecase) добавляются сюда же
// явным кодом — без DI-контейнеров.
package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/arrowwhi/infrastructure/observability/health"

	"github.com/arrowwhi/messenger-stream/internal/config"
	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
	"github.com/arrowwhi/messenger-stream/internal/pkg/password"
	"github.com/arrowwhi/messenger-stream/internal/repository/memory"
	"github.com/arrowwhi/messenger-stream/internal/repository/postgres"
	transporthttp "github.com/arrowwhi/messenger-stream/internal/transport/http"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
	calluc "github.com/arrowwhi/messenger-stream/internal/usecase/call"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
	"github.com/arrowwhi/messenger-stream/internal/usecase/ice"
	presenceuc "github.com/arrowwhi/messenger-stream/internal/usecase/presence"
	"github.com/arrowwhi/messenger-stream/web"
)

const serviceName = "messenger-stream"

// migrateTimeout ограничивает миграции при старте: зависание (например, база
// не отвечает или пул исчерпан) превращается в ошибку в логе и рестарт контейнера.
const migrateTimeout = 60 * time.Second

// Значения прошиваются линкером через -ldflags -X (Makefile, Dockerfile).
var (
	version   = "dev"
	commit    = "none"
	buildTime = "unknown"
)

// Version — строка версии для логов и подкоманды version.
func Version() string {
	return fmt.Sprintf("%s (%s, built %s)", version, commit, buildTime)
}

// Run поднимает сервис и блокируется до сигнала остановки или отмены ctx.
func Run(ctx context.Context, envFile string) error {
	cfg, err := config.Load(envFile)
	if err != nil {
		return err
	}

	logger.Init(logger.Config{
		Service: serviceName,
		Version: version,
		Env:     cfg.App.Env,
		Level:   cfg.App.LogLevel,
		Pretty:  !cfg.App.IsProd(),
	})

	logger.Info(ctx).
		Str("commit", commit).
		Str("build_time", buildTime).
		Str("addr", cfg.HTTP.Host+":"+cfg.HTTP.Port).
		Msg("starting messenger-stream")

	// --- инфраструктура ---
	pool, err := postgres.NewPool(ctx, cfg.Postgres)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := migrate(ctx, pool); err != nil {
		return err
	}

	checks := health.New()
	checks.Register("postgres", readinessCheck("postgres", pool.Healthcheck))

	// --- репозитории, usecase ---
	authSvc, err := newAuthService(pool, password.DefaultCost)
	if err != nil {
		return err
	}

	// Фоновая чистка просроченных сессий; останавливается вместе с сервером
	// (до закрытия пула — defer выполняется раньше pool.Close).
	bgCtx, stopBackground := context.WithCancel(ctx)
	var background sync.WaitGroup
	background.Go(func() { runSessionCleanup(bgCtx, authSvc, sessionCleanupInterval) })
	defer func() {
		stopBackground()
		background.Wait()
	}()

	// --- звонки: комнаты и гостевые токены в памяти процесса ---
	callStore := memory.NewCallStore()
	guestTokens := memory.NewGuestTokenStore()
	guestSessions, err := guest.NewSessions(guest.SessionsDeps{Rooms: callStore, Tokens: guestTokens})
	if err != nil {
		return err
	}
	background.Go(func() { runGuestCleanup(bgCtx, guestSessions, guestCleanupInterval) })

	// --- websocket: хаб ---
	// Захваченные соединения http.Server при остановке не закрывает — это
	// делает хук остановки hub.Shutdown.
	cookies := middleware.Cookies{Secure: cfg.HTTP.SecureCookies()}
	hub, err := ws.NewHub(ws.Deps{
		Auth:      authSvc,
		Members:   postgres.NewChatMemberRepo(pool),
		Guests:    ws.GuestAuth(guestSessions),
		Sessions:  authSvc,
		Cookies:   cookies,
		PublicURL: cfg.HTTP.BaseURL(),
	}, ws.HubConfig{})
	if err != nil {
		return err
	}
	// Перепроверка сессий живых соединений (сброс пароля другим процессом,
	// истечение, чистка) — в той же фоновой группе, что и чистка сессий.
	background.Go(func() { hub.RunSessionCheck(bgCtx) })

	// --- присутствие: соединения считает по хукам хаба ---
	presenceSvc, err := newPresenceService(pool, hub)
	if err != nil {
		return err
	}

	// --- переписка и звонки: события публикует хаб ---
	// Чат выводит удалённого участника из звонка (CallRoster), а звонок пишет
	// call_ended в чат (CallRecorder): сигнализация подставляется в roster
	// после сборки, до приёма запросов.
	roster := &callRoster{}
	chatSvc, err := newChatService(pool, hub, roster, presenceSvc)
	if err != nil {
		return err
	}
	callSvc, signaling, err := newCallService(pool, callStore, hub, chatSvc, guestTokens)
	if err != nil {
		return err
	}
	roster.signaling = signaling
	ws.RegisterCalls(hub, signaling)
	// Общий таймер звонков (освобождение мест после обрыва) — одна горутина;
	// останавливается хуком signaling.Shutdown или вместе с фоновыми задачами.
	background.Go(func() { signaling.Run(bgCtx) })

	// --- гости: ссылки и сессии; call.guest_link рассылает сигнализация (под
	// блокировкой входа в комнату) ---
	guestSvc, err := guest.NewService(guest.Deps{
		Rooms:     callStore,
		Tokens:    guestTokens,
		Chats:     postgres.NewChatRepo(pool),
		Members:   postgres.NewChatMemberRepo(pool),
		Links:     signaling,
		PublicURL: cfg.HTTP.BaseURL(),
	})
	if err != nil {
		return fmt.Errorf("build guest service: %w", err)
	}

	// --- лимиты частоты ---
	limits, err := newRateLimits(ctx, cfg.RateLimit)
	if err != nil {
		return err
	}
	// Обычно уборку останавливает хук сервера; defer — если старт прервётся
	// раньше. Повторный Close безопасен.
	defer func() { _ = limits.Close(context.WithoutCancel(ctx)) }()

	// --- http ---
	srv, err := transporthttp.NewServer(cfg.HTTP, transporthttp.DefaultTimeouts(cfg.App.ShutdownTimeout),
		cfg.RateLimit.TrustedProxyHops, checks,
		// Присутствие — после хаба: все соединения уже закрыты, Stop пишет
		// last_seen_at и событий «вышел» не шлёт.
		signaling.Shutdown, hub.Shutdown, presenceSvc.Stop, limits.Close)
	if err != nil {
		return err
	}

	spa := handler.NewSPA(web.Dist())
	if !spa.Built() {
		logger.Warn(ctx).Msg("frontend is not embedded (web/dist is empty): serving a stub page")
	}

	iceSvc, err := newICEService(ctx, cfg.ICE)
	if err != nil {
		return err
	}

	transporthttp.RegisterRoutes(srv.Router(), transporthttp.RouterDeps{
		SPA:          spa,
		WS:           hub,
		WSGuest:      hub.GuestHandler(),
		PublicOrigin: cfg.HTTP.PublicOrigin,
		API: &transporthttp.APIDeps{
			Auth:          authSvc,
			ICE:           iceSvc,
			Chats:         chatSvc,
			Calls:         callSvc,
			Guests:        middleware.GuestAuth(guestSessions),
			GuestLinks:    guestSvc,
			GuestAccess:   guestSvc,
			PublicOrigin:  cfg.HTTP.PublicOrigin,
			SecureCookies: cookies.Secure,
			WSSessions:    hub,
			RateLimits:    limits,
		},
	})

	// --- запуск ---
	if err := srv.Run(ctx); err != nil {
		return fmt.Errorf("run http server: %w", err)
	}

	logger.Info(ctx).Msg("messenger-stream stopped")

	return nil
}

// migrate применяет миграции с таймаутом и пишет в лог версию схемы.
func migrate(ctx context.Context, pool *postgres.Pool) error {
	ctx, cancel := context.WithTimeout(ctx, migrateTimeout)
	defer cancel()

	if err := postgres.Migrate(ctx, pool); err != nil {
		return err
	}

	schema, err := postgres.SchemaVersion(ctx, pool)
	if err != nil {
		// Миграции уже применены, версия нужна только для лога — старт не прерываем.
		logger.Warn(ctx).Err(err).Msg("migrations applied, but schema version is unknown")
		return nil
	}
	logger.Info(ctx).Int64("schema_version", schema).Msg("migrations applied")

	return nil
}

// sessionCleanupInterval — как часто удалять просроченные сессии.
const sessionCleanupInterval = time.Hour

// newAuthService собирает сценарии доступа поверх пула: репозитории,
// транзакции и bcrypt с заданной стоимостью.
func newAuthService(pool *postgres.Pool, bcryptCost int) (*auth.Service, error) {
	hasher, err := password.New(bcryptCost)
	if err != nil {
		return nil, err
	}
	svc, err := auth.NewService(auth.Deps{
		Users:    postgres.NewUserRepo(pool),
		Sessions: postgres.NewSessionRepo(pool),
		Invites:  postgres.NewInviteRepo(pool),
		Tx:       postgres.NewTransactor(pool),
		Hasher:   hasher,
	})
	if err != nil {
		return nil, fmt.Errorf("build auth service: %w", err)
	}
	return svc, nil
}

// newICEService собирает выдачу конфигурации ICE. Без TURN предупреждает в
// логе: звонки тогда проходят только при прямой связности. Секрет в лог не
// пишется.
func newICEService(ctx context.Context, c config.ICE) (*ice.Service, error) {
	svc, err := ice.NewService(ice.Config{
		STUNURLs: c.STUNURLs,
		TURNURLs: c.TURNURLs,
		Secret:   c.TURNSecret,
		TTL:      c.TURNTTL,
	})
	if err != nil {
		return nil, fmt.Errorf("build ice service: %w", err)
	}
	if !svc.TURNEnabled() {
		logger.Warn(ctx).Msg("turn is not configured: calls work only with direct connectivity")
	}
	return svc, nil
}

// newRateLimits создаёт лимиты частоты HTTP API. RATE_LIMIT_ENABLED=false —
// nil: все лимиты пропускают запросы, а nil.Close ничего не делает.
func newRateLimits(ctx context.Context, c config.RateLimit) (*middleware.RateLimits, error) {
	if !c.Enabled {
		logger.Warn(ctx).Msg("rate limits are disabled")
		return nil, nil
	}
	limits, err := middleware.NewRateLimits(middleware.RateLimitConfig{
		TrustedProxyHops: c.TrustedProxyHops,
		MaxKeys:          c.MaxKeys,
		MaxUserKeys:      config.MaxUserKeys,
	})
	if err != nil {
		return nil, fmt.Errorf("build rate limits: %w", err)
	}
	if c.TrustedProxyHops == 0 {
		logger.Warn(ctx).Msg("TRUSTED_PROXY_HOPS=0: rate limits key clients by RemoteAddr, " +
			"which clients can spoof via headers; use only without a proxy")
	}
	return limits, nil
}

// sessionCleaner — то, что умеет удалять просроченные сессии (auth.Service).
type sessionCleaner interface {
	DeleteExpiredSessions(ctx context.Context) (int64, error)
}

// runSessionCleanup удаляет просроченные сессии сразу и затем раз в interval,
// пока ctx не отменён. Ошибка одного прохода только пишется в лог.
func runSessionCleanup(ctx context.Context, c sessionCleaner, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		n, err := c.DeleteExpiredSessions(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			logger.Warn(ctx).Err(err).Msg("delete expired sessions failed")
		case n > 0:
			logger.Info(ctx).Int64("deleted", n).Msg("expired sessions deleted")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// guestCleanupInterval — как часто убирать токены гостей закрытых комнат. Погасший токен и так не проходит проверку; уборка лишь
// освобождает память.
const guestCleanupInterval = time.Minute

// guestCleaner — то, что умеет убирать погасшие токены гостей (guest.Sessions).
type guestCleaner interface {
	Cleanup(ctx context.Context) int
}

// runGuestCleanup убирает погасшие токены гостей раз в interval, пока ctx не
// отменён.
func runGuestCleanup(ctx context.Context, c guestCleaner, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if n := c.Cleanup(ctx); n > 0 {
				logger.Debug(ctx).Int("deleted", n).Msg("guest tokens cleaned up")
			}
		}
	}
}

// errUnavailable — обезличенная причина для /ready: отчёт виден снаружи, а
// текст ошибки драйвера может содержать хост, порт и имя пользователя базы.
var errUnavailable = errors.New("unavailable")

// readinessCheck оборачивает проверку зависимости для /ready: наружу уходит
// только «unavailable», полный текст ошибки — в лог.
func readinessCheck(name string, check health.CheckFunc) health.CheckFunc {
	return func(ctx context.Context) error {
		if err := check(ctx); err != nil {
			logger.Warn(ctx).Err(err).Str("check", name).Msg("readiness check failed")
			return errUnavailable
		}
		return nil
	}
}

// newPresenceService собирает присутствие и подписывает его на хуки хаба (до
// старта сервера). Гостей хаб в OnConnect не передаёт, в OnDisconnect они
// отсекаются здесь.
func newPresenceService(pool *postgres.Pool, hub *ws.Hub) (*presenceuc.Service, error) {
	repo := postgres.NewPresenceRepo(pool)
	svc, err := presenceuc.NewService(presenceuc.Deps{Contacts: repo, LastSeen: repo, Events: hub}, presenceuc.Config{})
	if err != nil {
		return nil, fmt.Errorf("build presence service: %w", err)
	}
	hub.OnConnect(func(ctx context.Context, c ws.Client) {
		svc.Connected(ctx, c.UserID, c.ConnID)
	})
	hub.OnDisconnect(func(ctx context.Context, c ws.Client) {
		if c.Guest == nil {
			svc.Disconnected(ctx, c.UserID)
		}
	})
	return svc, nil
}

// newChatService собирает сценарии переписки поверх пула; события публикует
// хаб WebSocket, удалённых участников выводит из звонка calls, смену круга
// видимости получает присутствие.
func newChatService(pool *postgres.Pool, events realtime.Publisher, calls chatuc.CallRoster, presence chatuc.PresenceNotifier) (*chatuc.Service, error) {
	svc, err := chatuc.NewService(chatuc.Deps{
		Chats:     postgres.NewChatRepo(pool),
		Members:   postgres.NewChatMemberRepo(pool),
		Messages:  postgres.NewChatMessageRepo(pool),
		Reactions: postgres.NewChatReactionRepo(pool),
		Tx:        postgres.NewTransactor(pool),
		Events:    events,
		Calls:     calls,
		Presence:  presence,
	})
	if err != nil {
		return nil, fmt.Errorf("build chat service: %w", err)
	}
	return svc, nil
}

// newCallService собирает звонки: общее на процесс хранилище комнат rooms
// (его же делят гостевые сценарии), сценарии поверх него и сигнализацию, которая рассылает события через хаб,
// пишет call_ended в чат через records и гасит токены гостей guestTokens при их выходе и конце звонка
// (соединения гостей закрывает хаб).
func newCallService(
	pool *postgres.Pool, rooms call.Store, hub *ws.Hub, records call.CallRecorder, guestTokens call.GuestRevoker,
) (*calluc.Service, *calluc.Signaling, error) {
	members := postgres.NewChatMemberRepo(pool)
	svc, err := calluc.NewService(calluc.Deps{
		Rooms:   rooms,
		Chats:   postgres.NewChatRepo(pool),
		Members: members,
		Users:   postgres.NewUserRepo(pool),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("build call service: %w", err)
	}
	signaling, err := calluc.NewSignaling(calluc.SignalingDeps{
		Calls:       svc,
		Events:      hub,
		Members:     members,
		UserChats:   members,
		Records:     records,
		GuestTokens: guestTokens,
		GuestConns:  hub,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("build call signaling: %w", err)
	}
	return svc, signaling, nil
}

// callRoster — CallRoster переписки поверх сигнализации звонков; signaling
// подставляется после сборки (чат и звонки зависят друг от друга) и до
// приёма запросов.
type callRoster struct {
	signaling *calluc.Signaling
}

func (r *callRoster) RemoveUser(ctx context.Context, chatID, userID int64) {
	if r.signaling != nil {
		r.signaling.RemoveUser(ctx, chatID, userID)
	}
}
