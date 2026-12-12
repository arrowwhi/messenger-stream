package presence

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/presence"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
)

// DefaultGrace — пауза после закрытия последнего соединения, прежде чем
// пользователь считается вышедшим.
const DefaultGrace = 30 * time.Second

// jobTimeout ограничивает одну фоновую задачу (запросы к базе и рассылка).
const jobTimeout = 10 * time.Second

// stopWriteTimeout ограничивает запись last_seen_at при остановке: она идёт на
// своём контексте, чтобы истёкший к этому моменту срок остановки сервера её не отменил.
const stopWriteTimeout = 3 * time.Second

// Timer — отложенный вызов (time.Timer из AfterFunc).
type Timer interface {
	Stop() bool
}

// Clock — время и таймеры; тесты подменяют.
type Clock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) Timer
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }

// Config — настройки сервиса; нулевые поля — значения по умолчанию.
type Config struct {
	// Grace — пауза при уходе (DefaultGrace); тесты задают короткую.
	Grace time.Duration
}

// Deps — зависимости сервиса. Clock можно не задавать (системное время).
type Deps struct {
	Contacts presence.Contacts
	LastSeen presence.LastSeenStore
	Events   realtime.Publisher
	Clock    Clock
}

// state — присутствие одного пользователя в памяти.
type state struct {
	// conns — открытые соединения /ws.
	conns int
	// online — объявленный статус: true с первого соединения до конца паузы
	// после последнего.
	online bool
	// epoch растёт при каждой смене online: фоновая рассылка устаревшего
	// перехода отбрасывается.
	epoch uint64
	// leaving — идёт пауза после ухода последнего соединения.
	leaving *leave
	// lastSeen — когда ушло последнее соединение (нулевое — в этом процессе
	// не уходил); новее значения из базы, пока запись не дошла.
	lastSeen time.Time
}

// leave — пауза после ухода: таймер и момент ухода.
type leave struct {
	at    time.Time
	timer Timer
}

// Service — присутствие: счётчик соединений на пользователя, пауза при
// уходе, рассылка presence.changed соседям по чатам и presence.snapshot.
//
// Порядок кадров. Все рассылки идут под мьютексом сервиса, а Publisher не
// блокируется (ставит кадр в очередь соединения). Снимок собирается из
// состояния в памяти под тем же мьютексом, под которым рассылаются
// изменения, поэтому presence.changed либо уже учтён в снимке, либо
// встаёт в очередь после него. Запросы к базе — вне мьютекса, в фоновых
// горутинах (хуки хаба не ждут базу).
type Service struct {
	contacts presence.Contacts
	lastSeen presence.LastSeenStore
	events   realtime.Publisher
	clock    Clock
	grace    time.Duration

	// spawn запускает фоновую задачу; тесты выполняют её сразу.
	spawn func(fn func())
	wg    sync.WaitGroup

	mu sync.Mutex
	// users не чистится: записей столько, сколько пользователей подключалось с
	// запуска (десятки), а кэш last_seen в них нужен снимкам.
	users   map[int64]*state
	stopped bool
}

// NewService собирает сервис.
func NewService(d Deps, cfg Config) (*Service, error) {
	if d.Contacts == nil || d.LastSeen == nil || d.Events == nil {
		return nil, errors.New("presence: contacts, last seen store and publisher are required")
	}
	if d.Clock == nil {
		d.Clock = realClock{}
	}
	if cfg.Grace <= 0 {
		cfg.Grace = DefaultGrace
	}
	return &Service{
		contacts: d.Contacts,
		lastSeen: d.LastSeen,
		events:   d.Events,
		clock:    d.Clock,
		grace:    cfg.Grace,
		spawn:    func(fn func()) { go fn() },
		users:    make(map[int64]*state),
	}, nil
}

// Connected — у пользователя открылось соединение conn (только /ws). Первое
// соединение (вне паузы) — переход в сеть: соседям presence.changed. Каждому
// соединению — свой presence.snapshot (встанет в очередь после ready).
// Соединение в паузе после ухода отменяет её без событий.
func (s *Service) Connected(ctx context.Context, userID int64, conn realtime.ConnID) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	st := s.user(userID)
	st.conns++
	if st.leaving != nil {
		st.leaving.timer.Stop()
		st.leaving = nil
	}
	cameOnline := !st.online
	if cameOnline {
		st.online = true
		st.epoch++
	}
	epoch := st.epoch
	s.wg.Add(1)
	s.mu.Unlock()

	s.background(ctx, func(ctx context.Context) {
		if cameOnline {
			s.writeLastSeen(ctx, []int64{userID}, s.clock.Now())
			s.announce(ctx, userID, epoch)
		}
		s.snapshot(ctx, userID, conn)
	})
}

// Disconnected — соединение пользователя закрылось. Ушло последнее —
// начинается пауза; если за неё никто не подключился, пользователь выходит
// из сети (presence.changed соседям, запись last_seen_at). Лишний вызов (без
// парного Connected) ничего не делает.
func (s *Service) Disconnected(_ context.Context, userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.users[userID]
	if s.stopped || st == nil || st.conns == 0 {
		return
	}
	st.conns--
	if st.conns > 0 {
		return
	}
	l := &leave{at: s.clock.Now()}
	// Таймер срабатывает после ответа хуку: контекста вызывающего у него уже нет.
	l.timer = s.clock.AfterFunc(s.grace, func() { s.expire(userID, l) }) //nolint:contextcheck // своя фоновая работа
	st.leaving = l
}

// expire — пауза l истекла: пользователь вышел из сети.
func (s *Service) expire(userID int64, l *leave) {
	s.mu.Lock()
	st := s.users[userID]
	if s.stopped || st == nil || st.leaving != l {
		// Пауза отменена подключением или остановкой, пока таймер ждал мьютекс.
		s.mu.Unlock()
		return
	}
	st.leaving = nil
	st.online = false
	st.epoch++
	st.lastSeen = l.at
	epoch := st.epoch
	s.wg.Add(1)
	s.mu.Unlock()

	s.background(context.Background(), func(ctx context.Context) {
		s.writeLastSeen(ctx, []int64{userID}, l.at)
		s.announce(ctx, userID, epoch)
	})
}

// ContactsChanged — круг видимости пользователей изменился (первое сообщение
// в личном чате, группа, состав группы): каждому подключённому из них —
// свежий presence.snapshot во все соединения. Вызывается после фиксации.
func (s *Service) ContactsChanged(ctx context.Context, userIDs []int64) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	var connected []int64
	for _, id := range userIDs {
		if st := s.users[id]; st != nil && st.conns > 0 {
			connected = append(connected, id)
		}
	}
	if len(connected) == 0 {
		s.mu.Unlock()
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()

	s.background(ctx, func(ctx context.Context) {
		for _, id := range connected {
			s.snapshot(ctx, id, "")
		}
	})
}

// Stop — хук остановки сервера; вызывается после остановки хаба (все
// соединения уже ушли, у всех идёт пауза). Гасит таймеры, дожидается фоновых
// задач и записывает last_seen_at: тем, кто в сети, — время остановки, тем, кто
// в паузе, — время ухода (обычно один запрос; по одному на каждое время ухода).
// Запись идёт на своём контексте со сроком stopWriteTimeout. Событий «вышел»
// никому не шлёт: соединений уже нет. Повторный вызов ничего не делает.
func (s *Service) Stop(ctx context.Context) error {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil
	}
	s.stopped = true
	now := s.clock.Now()
	// Кто в сети — уходит сейчас; кто в паузе — ушёл в момент последнего отключения.
	byTime := make(map[time.Time][]int64)
	for id, st := range s.users {
		if !st.online {
			continue
		}
		at := now
		if st.leaving != nil {
			st.leaving.timer.Stop()
			at = st.leaving.at
			st.leaving = nil
		}
		byTime[at] = append(byTime[at], id)
	}
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		logger.Warn(ctx).Msg("presence background jobs did not finish in time")
	}
	if len(byTime) == 0 {
		return nil
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopWriteTimeout)
	defer cancel()
	// Обычно один UPDATE (все в сети); по одному на каждое время ухода тех, кто в паузе.
	saved := 0
	var errs []error
	for at, ids := range byTime {
		slices.Sort(ids)
		if err := s.lastSeen.SetLastSeen(wctx, ids, at); err != nil {
			errs = append(errs, err)
			continue
		}
		saved += len(ids)
	}
	logger.Info(ctx).Int("users", saved).Msg("presence last seen saved")
	return errors.Join(errs...)
}

// user — состояние пользователя (под s.mu), создаётся при первом обращении.
func (s *Service) user(id int64) *state {
	st := s.users[id]
	if st == nil {
		st = &state{}
		s.users[id] = st
	}
	return st
}

// background выполняет fn в фоне на контексте без отмены (значения лога
// сохраняются) со сроком jobTimeout. Вызывающий уже сделал s.wg.Add(1) под
// мьютексом, проверив, что сервис не остановлен.
func (s *Service) background(ctx context.Context, fn func(ctx context.Context)) {
	ctx = context.WithoutCancel(ctx)
	s.spawn(func() {
		defer s.wg.Done()
		ctx, cancel := context.WithTimeout(ctx, jobTimeout)
		defer cancel()
		fn(ctx)
	})
}

// writeLastSeen записывает last_seen_at; ошибка только в лог (в памяти
// значение есть, при остановке запишется снова).
func (s *Service) writeLastSeen(ctx context.Context, ids []int64, at time.Time) {
	if err := s.lastSeen.SetLastSeen(ctx, ids, at); err != nil {
		logger.Warn(ctx).Err(err).Msg("presence last seen write failed")
	}
}

// announce рассылает текущий статус пользователя его соседям, если с момента
// перехода epoch статус не менялся (иначе устаревший переход отбрасывается —
// новый разошлёт свой).
func (s *Service) announce(ctx context.Context, userID int64, epoch uint64) {
	contacts, err := s.contacts.Contacts(ctx, userID)
	if err != nil {
		logger.Warn(ctx).Err(err).Int64("user_id", userID).Msg("presence contacts failed")
		return
	}
	if len(contacts) == 0 {
		return
	}
	ids := make([]int64, 0, len(contacts))
	for _, c := range contacts {
		ids = append(ids, c.UserID)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.users[userID]
	if s.stopped || st == nil || st.epoch != epoch {
		return
	}
	s.events.ToUsers(ctx, ids, presence.Changed{Status: s.status(userID, time.Time{})})
}

// snapshot отправляет снимок соседей пользователя одному соединению conn или
// (conn пуст) всем его соединениям.
func (s *Service) snapshot(ctx context.Context, userID int64, conn realtime.ConnID) {
	contacts, err := s.contacts.Contacts(ctx, userID)
	if err != nil {
		logger.Warn(ctx).Err(err).Int64("user_id", userID).Msg("presence snapshot failed")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	snap := presence.Snapshot{Users: make([]presence.Status, 0, len(contacts))}
	for _, c := range contacts {
		snap.Users = append(snap.Users, s.status(c.UserID, c.LastSeenAt))
	}
	if conn != "" {
		s.events.ToConn(ctx, conn, snap)
	} else {
		s.events.ToUser(ctx, userID, snap)
	}
}

// status — статус пользователя по памяти (под s.mu); stored — last_seen_at из
// базы, если память о нём ничего не знает или знает более старое.
func (s *Service) status(id int64, stored time.Time) presence.Status {
	st := s.users[id]
	if st != nil && st.online {
		return presence.Status{UserID: id, Online: true}
	}
	seen := stored
	if st != nil && st.lastSeen.After(seen) {
		seen = st.lastSeen
	}
	return presence.Status{UserID: id, LastSeenAt: seen}
}
