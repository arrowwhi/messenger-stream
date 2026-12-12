package call

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/pkg/logger"
)

// Значения SignalingDeps по умолчанию.
const (
	// DefaultSweepInterval — шаг общей уборки: место после обрыва
	// освобождается не позже ReconnectGrace + шаг.
	DefaultSweepInterval = 2 * time.Second
	// DefaultShutdownBudget — сколько остановка сервера тратит на закрытие
	// комнат и запись call_ended в чаты.
	DefaultShutdownBudget = 3 * time.Second
	// publishTimeout — срок рассылки после операции (чтение участников чата
	// для call.summary, запись call_ended).
	publishTimeout = 5 * time.Second
)

// SignalingDeps — зависимости сигнализации. Calls, Events, Members,
// UserChats и Records обязательны.
type SignalingDeps struct {
	// Calls — состояние комнат.
	Calls *Service
	// Events — рассылка кадров (хаб WebSocket).
	Events realtime.Publisher
	// Members — участники чата: получатели call.summary.
	Members call.MemberLister
	// UserChats — чаты пользователя: идущие звонки для ready.
	UserChats call.UserChatLister
	// Records — запись call_ended и call_missed в чат (usecase chat).
	Records call.CallRecorder
	// SweepInterval — шаг общей уборки (Run); 0 — DefaultSweepInterval.
	SweepInterval time.Duration
	// ShutdownBudget — потолок времени Shutdown; 0 — DefaultShutdownBudget.
	ShutdownBudget time.Duration
	// GuestTokens и GuestConns — гашение токенов и закрытие соединений
	// гостей при их выходе и конце звонка (signaling_guest.go); nil — не
	// гасить и не закрывать (тесты без гостей).
	GuestTokens call.GuestRevoker
	GuestConns  call.GuestConns
}

// Signaling — сигнализация звонков поверх Service: выполняет операцию над
// комнатами и рассылает её результат через realtime.Publisher. Здесь (а не в
// транспорте) решается, кому какое событие:
//
//   - call.peer.joined — остальным в комнате (вошедшему — call.state);
//   - call.peer.left — оставшимся в комнате и самому ушедшему месту, если у
//     него есть соединение (при replaced — старой вкладке);
//   - call.peer.updated, call.screen, call.chat — всем в комнате;
//   - call.ended — местам из CallEnded.Remaining (в личном звонке — и тому,
//     чей уход его закрыл); у неотвеченного вызова — и вызываемому (места у
//     него нет): всем его соединениям, при отклонении — кроме отклонившего
//     (declined_elsewhere), при «занят» — никому;
//   - call.ring — всем соединениям вызываемого;
//   - call.summary — участникам чата, если состав комнаты изменился или
//     звонок закончился; неотвеченный вызов в сводку не попадает;
//   - call.state — только вошедшему соединению; при принятии вызова — ещё и
//     звонящему (active), другим вкладкам вызываемого — call.ended
//     {answered_elsewhere}.
//
// Получатели — соединения (ConnID) мест; удерживаемые после обрыва места без
// соединения пропускаются. События идут в порядке Result.Events: при входе в
// другой звонок события прежней комнаты — первыми. Результат публикуется и
// тогда, когда операция вернула ошибку вместе с событиями (JoinGuest).
//
// Порядок. Операция над хранилищем и постановка кадров комнат (call.*,
// call.state) в очереди соединений выполняются под одной блокировкой mu —
// атомарно относительно других операций. Поэтому вошедший получает
// call.state раньше любых call.peer.* о тех, кто вошёл после него, а события
// одной комнаты приходят всем в одном порядке. Под mu нет обращений к базе:
// чтения для входа (чат, участие, профиль) — до неё; участники чата для
// call.summary и запись call_ended — после. Сводку call.summary берём не из
// результата операции, а из хранилища в момент отправки, и отправляем её
// тоже под mu: какая бы операция ни отправила сводку последней, в ней
// актуальное состояние чата — устаревшая сводка не может прийти последней.
//
// Закрытие комнаты (CallEnded) с состоявшимся разговором записывается в чат
// системным call_ended (автор — LastUserID), несостоявшийся личный вызов —
// call_missed {reason} (автор — звонящий) через порт CallRecorder; ошибка
// записи — в лог, рассылку остального не ломает.
//
// Таймеров на комнату или участника нет: одна горутина Run с общим тикером
// вызывает Sweep (освобождение мест, не вернувшихся за ReconnectGrace, и
// таймаут личного вызова).
type Signaling struct {
	calls     *Service
	events    realtime.Publisher
	offer     realtime.Offerer // nil — publisher без отказа (call.signal через ToConn)
	members   call.MemberLister
	userChats call.UserChatLister
	records   call.CallRecorder
	guestTok  call.GuestRevoker // nil — без гашения токенов гостей
	guestConn call.GuestConns   // nil — без закрытия соединений гостей

	sweepInterval  time.Duration
	shutdownBudget time.Duration

	// mu упорядочивает операции над комнатами вместе с постановкой их кадров
	// в очереди (см. «Порядок»). Под ней — только память и неблокирующая
	// постановка в очереди.
	mu sync.Mutex
	// closing — идёт остановка: новые входы отклоняются (ErrUnavailable).
	// Под mu.
	closing  bool
	stopOnce sync.Once
	stop     chan struct{}
}

// NewSignaling собирает сигнализацию.
func NewSignaling(d SignalingDeps) (*Signaling, error) {
	if d.Calls == nil || d.Events == nil || d.Members == nil || d.UserChats == nil || d.Records == nil {
		return nil, errors.New("call: signaling needs calls, events, members, user chats and records")
	}
	s := &Signaling{
		calls:          d.Calls,
		events:         d.Events,
		members:        d.Members,
		userChats:      d.UserChats,
		records:        d.Records,
		guestTok:       d.GuestTokens,
		guestConn:      d.GuestConns,
		sweepInterval:  d.SweepInterval,
		shutdownBudget: d.ShutdownBudget,
		stop:           make(chan struct{}),
	}
	s.offer, _ = d.Events.(realtime.Offerer)
	if s.sweepInterval <= 0 {
		s.sweepInterval = DefaultSweepInterval
	}
	if s.shutdownBudget <= 0 {
		s.shutdownBudget = DefaultShutdownBudget
	}
	return s, nil
}

// --- команды соединения ---

// Join — call.join пользователя: вход в звонок чата. Вошедшему соединению —
// call.state (с гостевой ссылкой), остальным — события входа. Возвращает
// call_id для ack.
func (s *Signaling) Join(ctx context.Context, req JoinRequest) (call.ID, error) {
	in, err := s.calls.prepareJoin(ctx, req)
	if err != nil {
		return call.ID{}, err
	}
	return s.joined(ctx, req.Conn, false, func() (call.JoinResult, error) {
		return s.calls.joinPrepared(in)
	})
}

// JoinGuest — call.join гостя по данным гостевой сессии. Как и Join, но
// call.state без гостевой ссылки. Хранилище может вернуть ErrCallNotFound
// вместе с событиями закрытия прежней комнаты соединения — они рассылаются,
// ошибка возвращается.
//
// Сессия гостя проверяется под mu, вместе со входом (токены гаснут тоже под
// mu, в dropGuests): соединение, прошедшее guest.auth до гашения токена
// (вторая вкладка, пока первая выходила), получает user.ErrUnauthorized.
// Сессия погасла или звонка уже нет — токен гаснет, а соединение
// закрывается после ответа на команду (guestGone, после joined, вне mu).
func (s *Signaling) JoinGuest(ctx context.Context, req GuestJoinRequest) (call.ID, error) {
	id, err := s.joined(ctx, req.Conn, true, func() (call.JoinResult, error) {
		if s.guestTok != nil && !s.guestTok.HasPeer(req.PeerID) {
			return call.JoinResult{}, fmt.Errorf("%w: guest session revoked", user.ErrUnauthorized)
		}
		return s.calls.JoinGuest(ctx, req)
	})
	if errors.Is(err, call.ErrCallNotFound) || errors.Is(err, user.ErrUnauthorized) {
		s.guestGone(ctx, req.PeerID)
	}
	return id, err
}

// joined выполняет вход op и рассылает итог: под mu — события (и при
// ошибке), затем call.state вошедшему; после — сводки и записи в чаты. Во
// время остановки — ErrUnavailable (проверка под той же mu, что и вход:
// войти в уже закрытые Shutdown комнаты нельзя).
func (s *Signaling) joined(
	ctx context.Context, conn call.ConnID, guest bool, op func() (call.JoinResult, error),
) (call.ID, error) {
	res, err := s.enter(ctx, conn, guest, op)
	if err != nil {
		return call.ID{}, err
	}
	if res.Room == nil {
		return call.ID{}, call.ErrCallNotFound
	}
	return res.Room.ID, nil
}

// enter — общая часть входа в комнату (call.join, call.invite, call.accept):
// под mu — операция op и её события (и при ошибке), затем call.state
// вошедшему соединению conn; после — сводки и записи в чаты. Во время
// остановки — ErrUnavailable.
func (s *Signaling) enter(
	ctx context.Context, conn call.ConnID, guest bool, op func() (call.JoinResult, error),
) (call.JoinResult, error) {
	pctx, cancel := detached(ctx)
	defer cancel()
	var p pending
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return call.JoinResult{}, call.ErrUnavailable
	}
	res, err := op()
	s.publishFrames(pctx, res.Result, conn, &p)
	if err == nil && res.Room != nil {
		s.events.ToConn(pctx, realtime.ConnID(conn), call.StateView{
			Room: *res.Room, Self: res.Self.ID, Chat: res.Chat, ForGuest: guest,
		})
	}
	s.mu.Unlock()
	s.settle(pctx, &p)
	return res, err
}

// Leave — call.leave.
func (s *Signaling) Leave(ctx context.Context, conn call.ConnID, callID call.ID) error {
	return s.apply(ctx, func() (call.Result, error) { return s.calls.Leave(ctx, conn, callID) })
}

// SetMedia — call.media.
func (s *Signaling) SetMedia(ctx context.Context, conn call.ConnID, callID call.ID, muted, micAvailable bool) error {
	return s.apply(ctx, func() (call.Result, error) {
		return s.calls.SetMedia(ctx, conn, callID, muted, micAvailable)
	})
}

// StartScreen — call.screen.start.
func (s *Signaling) StartScreen(ctx context.Context, conn call.ConnID, callID call.ID) error {
	return s.apply(ctx, func() (call.Result, error) { return s.calls.StartScreen(ctx, conn, callID) })
}

// StopScreen — call.screen.stop.
func (s *Signaling) StopScreen(ctx context.Context, conn call.ConnID, callID call.ID) error {
	return s.apply(ctx, func() (call.Result, error) { return s.calls.StopScreen(ctx, conn, callID) })
}

// SendChat — call.chat.send. Повтор client_id — без рассылки (только ack).
func (s *Signaling) SendChat(ctx context.Context, conn call.ConnID, callID call.ID, clientID call.ClientID, text string) error {
	return s.apply(ctx, func() (call.Result, error) {
		res, err := s.calls.SendChat(ctx, conn, callID, clientID, text)
		return res.Result, err
	})
}

// Signal — call.signal: пересылка данных WebRTC от места соединения conn
// месту to той же комнаты. data не разбирается. Комнаты нет —
// ErrCallNotFound; соединение не в этой комнате — ErrNotInCall; адресата в
// комнате нет — ErrPeerNotFound. Адресат переподключается (у места нет
// соединения) — сигнал теряется без ошибки: вернувшись, адресат войдёт
// заново и согласует соединения с нуля.
//
// Если publisher умеет отказывать (realtime.Offerer), а очередь адресата
// близка к пределу, сигнал не ставится и отправитель получает
// ErrPeerOverloaded: перегрузку от всплеска сигналов несёт отправитель, а не
// соединение адресата (иначе его закрыло бы переполнение очереди).
//
// Блокировка mu не нужна: сигнал адресуется месту, которое отправитель уже
// знает из своих кадров комнаты, а они ставятся в очереди под mu.
func (s *Signaling) Signal(
	ctx context.Context, conn call.ConnID, callID call.ID, to call.PeerID, kind call.SignalKind, data []byte,
) error {
	seat, ok := s.calls.Seat(ctx, conn)
	if !ok || seat.CallID != callID {
		if _, err := s.calls.Snapshot(ctx, callID); err != nil {
			return err
		}
		return call.ErrNotInCall
	}
	snap, err := s.calls.Snapshot(ctx, callID)
	if err != nil {
		return err
	}
	target, ok := snap.Peer(to)
	if !ok {
		return call.ErrPeerNotFound
	}
	if target.ConnID == "" {
		return nil
	}
	ev := call.Signal{CallID: callID, From: seat.Peer.ID, Kind: kind, Data: data}
	if s.offer != nil {
		if !s.offer.OfferConn(ctx, realtime.ConnID(target.ConnID), ev) {
			return call.ErrPeerOverloaded
		}
		return nil
	}
	s.events.ToConn(ctx, realtime.ConnID(target.ConnID), ev)
	return nil
}

// ConnectionLost — соединение закрылось: место удерживается ReconnectGrace,
// участникам — call.peer.updated {reconnecting: true}.
func (s *Signaling) ConnectionLost(ctx context.Context, conn call.ConnID) {
	_ = s.apply(ctx, func() (call.Result, error) { return s.calls.ConnectionLost(ctx, conn), nil })
}

// RemoveUser выводит пользователя из звонка чата (удалён из группы или
// вышел) и рассылает итог: call.peer.left {left}, call.summary, при закрытии —
// call.ended и call_ended в чат. Реализует usecase/chat.CallRoster.
func (s *Signaling) RemoveUser(ctx context.Context, chatID, userID int64) {
	_ = s.apply(ctx, func() (call.Result, error) { return s.calls.RemoveUser(ctx, chatID, userID), nil })
}

// UserReady — идущие звонки в чатах пользователя (ready.calls) и вызовы,
// которые сейчас ему звонят (ready.ringing).
func (s *Signaling) UserReady(ctx context.Context, userID int64) ([]call.Summary, []call.RingStarted, error) {
	ringing, err := s.calls.Ringing(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	ids, err := s.userChats.ChatIDs(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	if len(ids) == 0 {
		return nil, ringing, nil
	}
	return s.calls.ActiveCalls(ctx, ids), ringing, nil
}

// --- уборка и остановка ---

// Run — общий таймер звонков: раз в SweepInterval вызывает Sweep. Одна
// горутина на процесс; выходит по отмене ctx или по Shutdown.
func (s *Signaling) Run(ctx context.Context) {
	t := time.NewTicker(s.sweepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stop:
			return
		case <-t.C:
			s.Sweep(ctx)
		}
	}
}

// Sweep — один проход уборки: освобождает места, не вернувшиеся за
// ReconnectGrace (call.peer.left {lost}, снятие экрана, закрытие комнаты),
// закрывает личные вызовы, не принятые за RingTimeout (call.ended
// {no_answer} обоим, call_missed в чат), и рассылает итог.
func (s *Signaling) Sweep(ctx context.Context) {
	pctx, cancel := detached(ctx)
	defer cancel()
	var p pending
	s.mu.Lock()
	for _, res := range s.calls.ExpireLost(pctx) {
		s.publishFrames(pctx, res, "", &p)
	}
	for _, res := range s.calls.ExpireRinging(pctx) {
		s.publishFrames(pctx, res, "", &p)
	}
	s.mu.Unlock()
	s.settle(pctx, &p)
}

// Shutdown — хук остановки сервера (до остановки хаба): останавливает Run,
// отклоняет новые входы и закрывает все комнаты — участникам call.ended
// {ended}, участникам чатов call.summary {call: null}, в чаты — call_ended.
// Комнаты живут только в памяти и с процессом исчезли бы молча; так история
// чата остаётся полной, а клиенты видят конец звонка (рестарт сервера —
// причина ended по контракту). Флаг остановки ставится под mu вместе с
// закрытием комнат: вход, начатый раньше, успевает до CloseAll и закрывается
// вместе со всеми, начатый позже — получает ErrUnavailable. Кадры ставятся
// в очереди сразу; хаб при своей остановке даёт очередям короткий дренаж.
// Сводки и записи — best-effort в пределах min(ShutdownBudget, трети
// оставшегося срока ctx): остановку не задерживают, не успевшие теряются
// (ошибки — в лог). Повторный вызов ничего не делает.
func (s *Signaling) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return nil
	}
	s.closing = true
	s.stopOnce.Do(func() { close(s.stop) })

	budget := s.shutdownBudget
	if dl, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(dl)/3)
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), max(budget, 0))
	defer cancel()
	results := s.calls.CloseAll(pctx)
	var p pending
	for _, res := range results {
		s.publishFrames(pctx, res, "", &p)
	}
	s.mu.Unlock()

	if len(results) > 0 {
		logger.Info(pctx).Int("rooms", len(results)).Msg("closing calls on shutdown")
	}
	if budget > 0 {
		s.settle(pctx, &p)
	}
	return nil
}

// --- рассылка ---

// pending — то, что операция оставляет на после mu: чаты, которым нужна
// call.summary, и закрытые звонки для записи в чат.
type pending struct {
	chats []int64
	ended []call.CallEnded
}

// addChat отмечает чат для call.summary (без повторов).
func (p *pending) addChat(chatID int64) {
	if !slices.Contains(p.chats, chatID) {
		p.chats = append(p.chats, chatID)
	}
}

// apply выполняет операцию над одной комнатой op под mu вместе с рассылкой
// её кадров, затем — сводки и записи. Возвращает ошибку операции: события
// публикуются, даже если она вернула ошибку вместе с ними.
func (s *Signaling) apply(ctx context.Context, op func() (call.Result, error)) error {
	pctx, cancel := detached(ctx)
	defer cancel()
	var p pending
	s.mu.Lock()
	res, err := op()
	s.publishFrames(pctx, res, "", &p)
	s.mu.Unlock()
	s.settle(pctx, &p)
	return err
}

// settle — часть рассылки после mu: call.summary участникам отмеченных чатов
// (список участников — из базы, вне mu; сама сводка — из хранилища под mu в
// момент отправки), затем запись закрытых звонков в чаты.
func (s *Signaling) settle(ctx context.Context, p *pending) {
	for _, chatID := range p.chats {
		ids, err := s.members.IDs(ctx, chatID)
		if err != nil {
			logger.Warn(ctx).Err(err).Int64("chat_id", chatID).Msg("call summary recipients failed")
			continue
		}
		s.mu.Lock()
		ev := call.SummaryChanged{ChatID: chatID}
		// Неотвеченный вызов в сводку не попадает (о нём знают лишь двое).
		if snap, ok := s.calls.snapshotByChat(chatID); ok && snap.State == call.StateActive {
			sum := snap.Summary()
			ev.Summary = &sum
		}
		s.events.ToUsers(ctx, ids, ev)
		s.mu.Unlock()
	}
	for _, ev := range p.ended {
		s.record(ctx, ev)
	}
}

// roomGroup — события одной комнаты внутри Result.
type roomGroup struct {
	callID  call.ID
	chatID  int64
	conns   []call.ConnID // получатели «всем в комнате»; вычисляются лениво
	known   bool
	changed bool // изменился состав (нужен call.summary)
	ended   bool
	// missed — комната неотвеченного вызова (идёт или закрылась): в сводке
	// её нет и не было.
	missed bool
}

// publishFrames ставит в очереди кадры событий res по порядку (вызывается
// под mu). joiner — соединение, которое этой операцией вошло в комнату
// res.Room: события этой комнаты ему не нужны (он получит call.state).
// Чаты для call.summary и закрытые звонки откладываются в p.
func (s *Signaling) publishFrames(ctx context.Context, res call.Result, joiner call.ConnID, p *pending) {
	if len(res.Events) == 0 {
		return
	}
	var g *roomGroup
	for _, e := range res.Events {
		callID, chatID := eventRoom(e)
		if g == nil || g.callID != callID {
			g.flush(p)
			g = &roomGroup{callID: callID, chatID: chatID}
			// Звонящий вернулся в свой неотвеченный вызов — сводка не нужна.
			g.missed = res.Room != nil && res.Room.ID == callID && res.Room.State == call.StateRinging
		}
		if g.chatID == 0 {
			g.chatID = chatID
		}
		skip := call.ConnID("")
		if res.Room != nil && res.Room.ID == callID {
			skip = joiner
		}
		switch ev := e.(type) {
		case call.CallStarted:
			g.changed = true
		case call.PeerJoined:
			g.changed = true
			s.toConns(ctx, without(s.roomConns(ctx, res, g), skip, ev.Peer.ConnID), ev)
		case call.PeerLeft:
			g.changed = true
			conns := without(s.roomConns(ctx, res, g), skip)
			if ev.Peer.ConnID != "" && ev.Peer.ConnID != skip {
				conns = appendUnique(conns, ev.Peer.ConnID)
			}
			s.toConns(ctx, conns, ev)
		case call.PeerUpdated:
			s.toConns(ctx, without(s.roomConns(ctx, res, g), skip), ev)
		case call.ScreenChanged:
			s.toConns(ctx, without(s.roomConns(ctx, res, g), skip), ev)
		case call.ChatMessageAdded:
			s.toConns(ctx, without(s.roomConns(ctx, res, g), skip), ev)
		case call.CallEnded:
			g.ended = true
			g.missed = ev.Ringing
			conns := call.PeerConns(ev.Remaining)
			if ev.Kind == call.KindDirect {
				// В личном звонке конец видят оба: и тот, кто положил трубку.
				for _, left := range leftPeers(res.Events, ev.CallID) {
					if left.ConnID != "" {
						conns = appendUnique(conns, left.ConnID)
					}
				}
			}
			s.toConns(ctx, conns, ev)
			if ev.Ringing {
				s.endRing(ctx, ev)
			}
			p.ended = append(p.ended, ev)
		case call.RingStarted:
			// Вызываемому места нет: call.ring всем его соединениям.
			s.events.ToUser(ctx, ev.CalleeID, ev)
		case call.CallAccepted:
			s.accepted(ctx, res, ev)
		}
	}
	g.flush(p)
	s.dropGuests(ctx, res.Events)
}

// roomConns — соединения мест комнаты группы g на момент рассылки: снимок
// из результата, при закрытии — Remaining, иначе текущий снимок хранилища
// (прежняя комната при переходе в другую).
func (s *Signaling) roomConns(ctx context.Context, res call.Result, g *roomGroup) []call.ConnID {
	if g.known {
		return g.conns
	}
	g.known = true
	switch {
	case res.Room != nil && res.Room.ID == g.callID:
		g.conns = res.Room.Conns()
	default:
		if ended, ok := endedOf(res.Events, g.callID); ok {
			g.conns = call.PeerConns(ended.Remaining)
		} else if snap, err := s.calls.Snapshot(ctx, g.callID); err == nil {
			g.conns = snap.Conns()
		}
	}
	return g.conns
}

// flush отмечает чат комнаты g для call.summary, если её состав изменился
// или звонок закончился. Неотвеченный вызов в сводке не показывается, поэтому
// и его конец (с уходом звонящего) сводки не требует.
func (g *roomGroup) flush(p *pending) {
	if g == nil || (!g.changed && !g.ended) || g.missed || g.chatID == 0 {
		return
	}
	p.addChat(g.chatID)
}

// endRing — call.ended вызываемому, когда неотвеченный вызов закрылся (места
// в комнате у него нет): при отклонении — остальным его вкладкам
// declined_elsewhere (отклонившей — только ack), при «занят» — ничего
// (вызов до него не дошёл), иначе (no_answer, cancelled, ended при
// остановке) — всем его соединениям с той же причиной.
func (s *Signaling) endRing(ctx context.Context, ev call.CallEnded) {
	if ev.CalleeID == 0 {
		return
	}
	switch ev.Reason {
	case call.EndBusy:
	case call.EndDeclined:
		s.events.ToUserExcept(ctx, ev.CalleeID, realtime.ConnID(ev.CalleeConn), elsewhere(ev, call.EndDeclinedElsewhere))
	default:
		s.events.ToUser(ctx, ev.CalleeID, ev)
	}
}

// accepted — рассылка принятия вызова (после PeerJoined вызываемого):
// звонящему — новый call.state (active, started_at — момент принятия),
// остальным вкладкам вызываемого — call.ended {answered_elsewhere}.
// Принявшая вкладка получает свой call.state как вошедшая (enter).
func (s *Signaling) accepted(ctx context.Context, res call.Result, ev call.CallAccepted) {
	if res.Room != nil && res.Room.ID == ev.CallID {
		for _, peer := range res.Room.Peers {
			if !peer.IsGuest && peer.UserID == ev.CallerID && peer.ConnID != "" {
				s.events.ToConn(ctx, realtime.ConnID(peer.ConnID), call.StateView{Room: *res.Room, Self: peer.ID})
			}
		}
	}
	s.events.ToUserExcept(ctx, ev.CalleeID, realtime.ConnID(ev.Conn), call.CallEnded{
		CallID: ev.CallID, ChatID: ev.ChatID, Kind: call.KindDirect, Reason: call.EndAnsweredElsewhere,
	})
}

// elsewhere — call.ended другим вкладкам вызываемого с причиной reason.
func elsewhere(ev call.CallEnded, reason call.EndReason) call.CallEnded {
	return call.CallEnded{CallID: ev.CallID, ChatID: ev.ChatID, Kind: ev.Kind, Reason: reason, Missed: true, Ringing: true}
}

// missedReasons — причины call.ended неотвеченного вызова → reason записи
// call_missed. Вызов, закрытый остановкой сервера (ended), пишется как
// no_answer: ответа не было.
var missedReasons = map[call.EndReason]chat.MissedReason{
	call.EndNoAnswer:  chat.MissedNoAnswer,
	call.EndDeclined:  chat.MissedDeclined,
	call.EndCancelled: chat.MissedCancelled,
	call.EndBusy:      chat.MissedBusy,
	call.EndEnded:     chat.MissedNoAnswer,
}

// record пишет итог звонка в чат: состоявшийся — call_ended (автор —
// LastUserID), несостоявшийся личный вызов — call_missed (автор —
// звонящий). Ошибка — в лог.
func (s *Signaling) record(ctx context.Context, ev call.CallEnded) {
	if ev.Missed {
		s.recordMissed(ctx, ev)
		return
	}
	if !ev.HasConversation() || ev.LastUserID == 0 {
		return
	}
	err := s.records.AddCallRecord(ctx, ev.ChatID, ev.LastUserID, chat.SystemEvent{
		Type: chat.EventCallEnded, DurationSec: int(ev.Duration / time.Second),
	})
	if err != nil {
		logger.Error(ctx).Err(err).Int64("chat_id", ev.ChatID).Str("call_id", ev.CallID.String()).
			Msg("record call_ended failed")
	}
}

// recordMissed пишет несостоявшийся вызов в чат (call_missed {reason}).
func (s *Signaling) recordMissed(ctx context.Context, ev call.CallEnded) {
	r := ev.Reason
	if ev.MissedReason != "" {
		r = ev.MissedReason
	}
	reason, ok := missedReasons[r]
	if !ok || ev.CallerID == 0 {
		return
	}
	err := s.records.AddCallRecord(ctx, ev.ChatID, ev.CallerID, chat.SystemEvent{
		Type: chat.EventCallMissed, MissedReason: reason,
	})
	if err != nil {
		logger.Error(ctx).Err(err).Int64("chat_id", ev.ChatID).Str("call_id", ev.CallID.String()).
			Msg("record call_missed failed")
	}
}

// toConns — кадр перечисленным соединениям (кодируется один раз).
func (s *Signaling) toConns(ctx context.Context, conns []call.ConnID, e realtime.Event) {
	if len(conns) == 0 {
		return
	}
	ids := make([]realtime.ConnID, len(conns))
	for i, c := range conns {
		ids[i] = realtime.ConnID(c)
	}
	s.events.ToConns(ctx, ids, e)
}

// eventRoom — комната события (call_id и чат).
func eventRoom(e call.Event) (call.ID, int64) {
	switch ev := e.(type) {
	case call.CallStarted:
		return ev.Summary.CallID, ev.Summary.ChatID
	case call.PeerJoined:
		return ev.CallID, ev.ChatID
	case call.PeerLeft:
		return ev.CallID, ev.ChatID
	case call.PeerUpdated:
		return ev.CallID, 0
	case call.ScreenChanged:
		return ev.CallID, 0
	case call.ChatMessageAdded:
		return ev.CallID, 0
	case call.CallEnded:
		return ev.CallID, ev.ChatID
	case call.RingStarted:
		return ev.CallID, ev.ChatID
	case call.CallAccepted:
		return ev.CallID, ev.ChatID
	}
	return call.ID{}, 0
}

// endedOf — CallEnded комнаты callID среди событий.
func endedOf(events []call.Event, callID call.ID) (call.CallEnded, bool) {
	for _, e := range events {
		if ev, ok := e.(call.CallEnded); ok && ev.CallID == callID {
			return ev, true
		}
	}
	return call.CallEnded{}, false
}

// leftPeers — места, ушедшие из комнаты callID этой операцией.
func leftPeers(events []call.Event, callID call.ID) []call.Peer {
	var out []call.Peer
	for _, e := range events {
		if ev, ok := e.(call.PeerLeft); ok && ev.CallID == callID {
			out = append(out, ev.Peer)
		}
	}
	return out
}

// without — conns без перечисленных (пустые значения игнорируются); новый срез.
func without(conns []call.ConnID, drop ...call.ConnID) []call.ConnID {
	out := make([]call.ConnID, 0, len(conns))
	for _, c := range conns {
		keep := true
		for _, d := range drop {
			if d != "" && c == d {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, c)
		}
	}
	return out
}

// appendUnique добавляет c, если его ещё нет.
func appendUnique(conns []call.ConnID, c call.ConnID) []call.ConnID {
	for _, x := range conns {
		if x == c {
			return conns
		}
	}
	return append(conns, c)
}

// detached — контекст для рассылки после операции: состояние комнат уже
// изменено, и обрыв соединения отправителя (отмена контекста команды) не
// должен терять события для остальных. Значения (логгер) сохраняются.
func detached(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
}
