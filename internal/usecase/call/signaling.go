package call

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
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
	// Records — запись call_ended в чат (usecase chat).
	Records call.CallRecorder
	// SweepInterval — шаг общей уборки (Run); 0 — DefaultSweepInterval.
	SweepInterval time.Duration
	// ShutdownBudget — потолок времени Shutdown; 0 — DefaultShutdownBudget.
	ShutdownBudget time.Duration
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
//     чей уход его закрыл);
//   - call.summary — участникам чата, один раз на комнату после её событий,
//     если состав изменился или звонок закончился;
//   - call.state — только вошедшему соединению.
//
// Получатели — соединения (ConnID) мест; удерживаемые после обрыва места без
// соединения пропускаются. События идут в порядке Result.Events: при входе в
// другой звонок события прежней комнаты — первыми. Результат публикуется и
// тогда, когда операция вернула ошибку вместе с событиями (JoinGuest).
//
// Закрытие комнаты (CallEnded) с состоявшимся разговором записывается в чат
// системным call_ended (автор — LastUserID) через порт CallRecorder; ошибка
// записи — в лог, рассылку остального не ломает.
//
// Таймеров на комнату или участника нет: одна горутина Run с общим тикером
// вызывает Sweep (освобождение мест, не вернувшихся за ReconnectGrace).
type Signaling struct {
	calls     *Service
	events    realtime.Publisher
	members   call.MemberLister
	userChats call.UserChatLister
	records   call.CallRecorder

	sweepInterval  time.Duration
	shutdownBudget time.Duration

	// closing — идёт остановка: новые входы отклоняются (ErrUnavailable).
	closing  atomic.Bool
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
		sweepInterval:  d.SweepInterval,
		shutdownBudget: d.ShutdownBudget,
		stop:           make(chan struct{}),
	}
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
	if s.closing.Load() {
		return call.ID{}, call.ErrUnavailable
	}
	res, err := s.calls.Join(ctx, req)
	return s.joined(ctx, res, req.Conn, false, err)
}

// JoinGuest — call.join гостя по данным гостевой сессии (подключит этап
// гостей). Как и Join, но call.state без гостевой ссылки. Хранилище может
// вернуть ErrCallNotFound вместе с событиями закрытия прежней комнаты
// соединения — они рассылаются, ошибка возвращается.
func (s *Signaling) JoinGuest(ctx context.Context, req GuestJoinRequest) (call.ID, error) {
	if s.closing.Load() {
		return call.ID{}, call.ErrUnavailable
	}
	res, err := s.calls.JoinGuest(ctx, req)
	return s.joined(ctx, res, req.Conn, true, err)
}

// joined рассылает итог входа: события (и при ошибке), затем call.state.
func (s *Signaling) joined(ctx context.Context, res call.JoinResult, conn call.ConnID, guest bool, err error) (call.ID, error) {
	pctx, cancel := detached(ctx)
	defer cancel()
	s.publish(pctx, res.Result, conn)
	if err != nil {
		return call.ID{}, err
	}
	if res.Room == nil {
		return call.ID{}, call.ErrCallNotFound
	}
	s.events.ToConn(pctx, realtime.ConnID(conn), call.StateView{
		Room: *res.Room, Self: res.Self.ID, Chat: res.Chat, ForGuest: guest,
	})
	return res.Room.ID, nil
}

// Leave — call.leave.
func (s *Signaling) Leave(ctx context.Context, conn call.ConnID, callID call.ID) error {
	res, err := s.calls.Leave(ctx, conn, callID)
	return s.finish(ctx, res, err)
}

// SetMedia — call.media.
func (s *Signaling) SetMedia(ctx context.Context, conn call.ConnID, callID call.ID, muted, micAvailable bool) error {
	res, err := s.calls.SetMedia(ctx, conn, callID, muted, micAvailable)
	return s.finish(ctx, res, err)
}

// StartScreen — call.screen.start.
func (s *Signaling) StartScreen(ctx context.Context, conn call.ConnID, callID call.ID) error {
	res, err := s.calls.StartScreen(ctx, conn, callID)
	return s.finish(ctx, res, err)
}

// StopScreen — call.screen.stop.
func (s *Signaling) StopScreen(ctx context.Context, conn call.ConnID, callID call.ID) error {
	res, err := s.calls.StopScreen(ctx, conn, callID)
	return s.finish(ctx, res, err)
}

// SendChat — call.chat.send. Повтор client_id — без рассылки (только ack).
func (s *Signaling) SendChat(ctx context.Context, conn call.ConnID, callID call.ID, clientID call.ClientID, text string) error {
	res, err := s.calls.SendChat(ctx, conn, callID, clientID, text)
	return s.finish(ctx, res.Result, err)
}

// Signal — call.signal: пересылка данных WebRTC от места соединения conn
// месту to той же комнаты. data не разбирается. Комнаты нет —
// ErrCallNotFound; соединение не в этой комнате — ErrNotInCall; адресата в
// комнате нет — ErrPeerNotFound. Адресат переподключается (у места нет
// соединения) — сигнал теряется без ошибки: вернувшись, адресат войдёт
// заново и согласует соединения с нуля.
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
	s.events.ToConn(ctx, realtime.ConnID(target.ConnID), call.Signal{
		CallID: callID, From: seat.Peer.ID, Kind: kind, Data: data,
	})
	return nil
}

// ConnectionLost — соединение закрылось: место удерживается ReconnectGrace,
// участникам — call.peer.updated {reconnecting: true}.
func (s *Signaling) ConnectionLost(ctx context.Context, conn call.ConnID) {
	res := s.calls.ConnectionLost(ctx, conn)
	pctx, cancel := detached(ctx)
	defer cancel()
	s.publish(pctx, res, "")
}

// RemoveUser выводит пользователя из звонка чата (удалён из группы или
// вышел) и рассылает итог: call.peer.left {left}, call.summary, при закрытии —
// call.ended и call_ended в чат. Реализует usecase/chat.CallRoster.
func (s *Signaling) RemoveUser(ctx context.Context, chatID, userID int64) {
	res := s.calls.RemoveUser(ctx, chatID, userID)
	pctx, cancel := detached(ctx)
	defer cancel()
	s.publish(pctx, res, "")
}

// UserReady — идущие звонки в чатах пользователя (ready.calls).
func (s *Signaling) UserReady(ctx context.Context, userID int64) ([]call.Summary, error) {
	ids, err := s.userChats.ChatIDs(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return s.calls.ActiveCalls(ctx, ids), nil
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
// ReconnectGrace (call.peer.left {lost}, снятие экрана, закрытие комнаты), и
// рассылает итог. Сюда же этап личного вызова добавит таймаут звонка.
func (s *Signaling) Sweep(ctx context.Context) {
	results := s.calls.ExpireLost(ctx)
	if len(results) == 0 {
		return
	}
	pctx, cancel := detached(ctx)
	defer cancel()
	for _, res := range results {
		s.publish(pctx, res, "")
	}
}

// Shutdown — хук остановки сервера (до остановки хаба): останавливает Run,
// отклоняет новые входы и закрывает все комнаты — участникам call.ended
// {ended}, участникам чатов call.summary {call: null}, в чаты — call_ended.
// Комнаты живут только в памяти и с процессом исчезли бы молча; так история
// чата остаётся полной, а клиенты видят конец звонка (рестарт сервера —
// причина ended по контракту). Всё — best-effort в пределах
// min(ShutdownBudget, трети оставшегося срока ctx): остановку не задерживает,
// не успевшие записи теряются (ошибки — в лог). Повторный вызов ничего не
// делает.
func (s *Signaling) Shutdown(ctx context.Context) error {
	if !s.closing.CompareAndSwap(false, true) {
		return nil
	}
	s.stopOnce.Do(func() { close(s.stop) })

	budget := s.shutdownBudget
	if dl, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(dl)/3)
	}
	if budget <= 0 {
		return nil
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget)
	defer cancel()
	results := s.calls.CloseAll(pctx)
	if len(results) > 0 {
		logger.Info(pctx).Int("rooms", len(results)).Msg("closing calls on shutdown")
	}
	// Сначала кадры (их успеют отправить писатели соединений, пока идут
	// записи в базу), затем записи в чаты.
	var ended []call.CallEnded
	for _, res := range results {
		s.publishFrames(pctx, res, "", func(ev call.CallEnded) { ended = append(ended, ev) })
	}
	for _, ev := range ended {
		s.record(pctx, ev)
	}
	return nil
}

// --- рассылка ---

// finish рассылает результат операции и возвращает её ошибку: события
// публикуются, даже если операция вернула ошибку вместе с ними.
func (s *Signaling) finish(ctx context.Context, res call.Result, err error) error {
	pctx, cancel := detached(ctx)
	defer cancel()
	s.publish(pctx, res, "")
	return err
}

// publish рассылает события результата и записывает итоги закрытых звонков
// в чаты. joiner — соединение, которое этой операцией вошло в комнату
// res.Room: события этой комнаты ему не нужны (он получит call.state).
func (s *Signaling) publish(ctx context.Context, res call.Result, joiner call.ConnID) {
	s.publishFrames(ctx, res, joiner, func(ev call.CallEnded) { s.record(ctx, ev) })
}

// roomGroup — события одной комнаты внутри Result.
type roomGroup struct {
	callID  call.ID
	chatID  int64
	conns   []call.ConnID // получатели «всем в комнате»; вычисляются лениво
	known   bool
	changed bool // изменился состав (нужен call.summary)
	ended   bool
}

// publishFrames рассылает кадры событий res по порядку; onEnded вызывается
// для каждого CallEnded сразу после кадров call.ended.
func (s *Signaling) publishFrames(ctx context.Context, res call.Result, joiner call.ConnID, onEnded func(call.CallEnded)) {
	if len(res.Events) == 0 {
		return
	}
	var g *roomGroup
	for _, e := range res.Events {
		callID, chatID := eventRoom(e)
		if g == nil || g.callID != callID {
			s.flushSummary(ctx, res, g)
			g = &roomGroup{callID: callID, chatID: chatID}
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
			onEnded(ev)
		}
	}
	s.flushSummary(ctx, res, g)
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

// flushSummary — call.summary участникам чата комнаты g, если её состав
// изменился или звонок закончился.
func (s *Signaling) flushSummary(ctx context.Context, res call.Result, g *roomGroup) {
	if g == nil || (!g.changed && !g.ended) || g.chatID == 0 {
		return
	}
	ev := call.SummaryChanged{ChatID: g.chatID}
	if !g.ended {
		switch {
		case res.Room != nil && res.Room.ID == g.callID:
			sum := res.Room.Summary()
			ev.Summary = &sum
		default:
			if snap, err := s.calls.Snapshot(ctx, g.callID); err == nil {
				sum := snap.Summary()
				ev.Summary = &sum
			}
		}
	}
	ids, err := s.members.IDs(ctx, g.chatID)
	if err != nil {
		logger.Warn(ctx).Err(err).Int64("chat_id", g.chatID).Msg("call summary recipients failed")
		return
	}
	s.events.ToUsers(ctx, ids, ev)
}

// record пишет состоявшийся звонок в чат (call_ended). Ошибка — в лог.
func (s *Signaling) record(ctx context.Context, ev call.CallEnded) {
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
