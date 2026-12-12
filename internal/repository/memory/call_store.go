package memory

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
)

// seatKey — место в комнате: по нему индексы соединений и пользователей
// указывают в комнату.
type seatKey struct {
	callID call.ID
	peerID call.PeerID
}

// CallStore — комнаты звонков в памяти процесса (порт call.Store). Все
// операции выполняются целиком под одним мьютексом: на одном сервере и при
// пяти местах в комнате это дешевле и проще, чем блокировки по комнатам, а
// операции, затрагивающие две комнаты (переход из звонка в звонок), остаются
// атомарными. Наружу отдаются только копии.
type CallStore struct {
	mu     sync.Mutex
	rooms  map[call.ID]*call.Room
	byChat map[int64]call.ID
	// byConn — места живых соединений; удерживаемых после обрыва здесь нет.
	byConn map[call.ConnID]seatKey
	// byUser — места пользователей (включая удерживаемые); гостей здесь нет.
	byUser map[int64]seatKey
	// byLink — комнаты по токену действующей гостевой ссылки
	// (call_store_guest.go); создаётся при первой ссылке.
	byLink map[string]call.ID
	// ringing — кому сейчас звонят: вызываемый → комната неотвеченного
	// вызова (call_store_direct.go). У пользователя не больше одного
	// неотвеченного вызова — входящего или исходящего.
	ringing map[int64]call.ID
}

var _ call.Store = (*CallStore)(nil)

// NewCallStore создаёт пустое хранилище.
func NewCallStore() *CallStore {
	return &CallStore{
		rooms:   make(map[call.ID]*call.Room),
		byChat:  make(map[int64]call.ID),
		byConn:  make(map[call.ConnID]seatKey),
		byUser:  make(map[int64]seatKey),
		ringing: make(map[int64]call.ID),
	}
}

// Join — см. call.Store.
func (s *CallStore) Join(in call.JoinInput) (call.JoinResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var target *call.Room
	if id, ok := s.byChat[in.ChatID]; ok {
		target = s.rooms[id]
	}
	if target == nil && in.Kind != call.KindGroup {
		return call.JoinResult{}, call.ErrCallNotFound
	}
	callerBack := target != nil && target.Ringing() && in.Peer.UserID == target.CallerID
	if target != nil && target.State != call.StateActive && !callerBack {
		// В неотвеченный вызов возвращается только звонящий (после обрыва или
		// с другой вкладки): его место заменяется.
		return call.JoinResult{}, call.ErrCallNotActive
	}

	old := s.oldSeats(in.Peer.UserID, true, in.Peer.ConnID)
	if target != nil && !s.hasRoomFor(target, old) {
		return call.JoinResult{}, call.ErrRoomFull
	}

	// Сначала — выход из других комнат: их события идут первыми.
	var events []call.Event
	events = s.leaveSeats(events, otherRooms(old, target), in.Now)

	created := target == nil
	if created {
		target = &call.Room{
			ID:          in.NewCallID,
			ChatID:      in.ChatID,
			Kind:        call.KindGroup,
			State:       call.StateActive,
			Title:       in.Title,
			StartedAt:   in.Now,
			ActiveSince: in.Now,
		}
		s.rooms[target.ID] = target
		s.byChat[target.ChatID] = target.ID
	}

	events = s.replaceInRoom(events, old, target, in.Now)

	p := in.Peer
	p.IsGuest = false
	p.Reconnecting = false
	p.LostAt = time.Time{}
	p.JoinedAt = in.Now
	s.addPeer(target, p)
	if created {
		events = append(events, call.CallStarted{Summary: target.Summary()})
	}
	events = append(events, call.PeerJoined{CallID: target.ID, ChatID: target.ChatID, Peer: p})

	return s.joinResult(target, p, events), nil
}

// JoinGuest — см. call.Store.
func (s *CallStore) JoinGuest(callID call.ID, p call.Peer, now time.Time) (call.JoinResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r := s.rooms[callID]
	if r == nil || r.Kind != call.KindGroup {
		return call.JoinResult{}, call.ErrCallNotFound
	}
	if r.State != call.StateActive {
		return call.JoinResult{}, call.ErrCallNotActive
	}

	old := s.oldSeats(0, false, p.ConnID)
	if _, ok := r.Peer(p.ID); ok && !containsSeat(old, seatKey{callID, p.ID}) {
		old = append(old, seatKey{callID, p.ID})
	}
	if !s.hasRoomFor(r, old) {
		return call.JoinResult{}, call.ErrRoomFull
	}

	// Гость заменяет только место гостя в этой комнате. Любое другое прежнее
	// место (в другой комнате или место пользователя на том же соединении)
	// освобождается как обычный уход — с правилом закрытия комнаты.
	var replace, leave []seatKey
	for _, key := range old {
		if prev, _ := s.rooms[key.callID].Peer(key.peerID); key.callID == r.ID && prev.IsGuest {
			replace = append(replace, key)
		} else {
			leave = append(leave, key)
		}
	}
	var events []call.Event
	events = s.leaveSeats(events, leave, now)
	if s.rooms[r.ID] != r {
		// Уход закрыл саму комнату (в ней не осталось пользователей): гость не
		// входит, а события закрытия нужно разослать.
		return call.JoinResult{Result: call.Result{Events: events}}, call.ErrCallNotFound
	}
	events = s.replaceInRoom(events, replace, r, now)

	p.UserID = 0
	p.IsGuest = true
	p.Reconnecting = false
	p.LostAt = time.Time{}
	p.JoinedAt = now
	s.addPeer(r, p)
	events = append(events, call.PeerJoined{CallID: r.ID, ChatID: r.ChatID, Peer: p})
	if len(replace) == 0 {
		// Замена места гостя — не вход: строка joined только при первом входе.
		events = s.guestLine(events, r, p, call.ChatJoined, now)
	}

	return s.joinResult(r, p, events), nil
}

// Leave — см. call.Store.
func (s *CallStore) Leave(conn call.ConnID, callID call.ID, now time.Time) (call.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, p, err := s.connPeer(conn, callID)
	if err != nil {
		return call.Result{}, err
	}
	events := s.removeAndClose(nil, r, p, call.LeftByUser, r.LeaveEndReason(), now)
	return s.result(r, events), nil
}

// RemoveUser — см. call.Store.
func (s *CallStore) RemoveUser(chatID, userID int64, now time.Time) call.Result {
	s.mu.Lock()
	defer s.mu.Unlock()

	id, ok := s.byChat[chatID]
	if !ok {
		return call.Result{}
	}
	r := s.rooms[id]
	p, ok := r.PeerByUser(userID)
	if !ok {
		return call.Result{}
	}
	events := s.removeAndClose(nil, r, p, call.LeftByUser, r.LeaveEndReason(), now)
	return s.result(r, events)
}

// ConnectionLost — см. call.Store.
func (s *CallStore) ConnectionLost(conn call.ConnID, now time.Time) call.Result {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, ok := s.byConn[conn]
	if !ok {
		return call.Result{}
	}
	delete(s.byConn, conn)
	r := s.rooms[key.callID]
	p := s.updatePeer(r, key.peerID, func(p *call.Peer) {
		p.ConnID = ""
		p.Reconnecting = true
		p.LostAt = now
	})
	return s.result(r, []call.Event{call.PeerUpdated{CallID: r.ID, Peer: p}})
}

// ExpireLost — см. call.Store.
func (s *CallStore) ExpireLost(now time.Time) []call.Result {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out []call.Result
	for _, r := range s.rooms {
		var expired []call.Peer
		for _, p := range r.Peers {
			if p.Reconnecting && !p.LostAt.IsZero() && !p.LostAt.Add(call.ReconnectGrace).After(now) {
				expired = append(expired, p)
			}
		}
		if len(expired) == 0 {
			continue
		}
		var events []call.Event
		for _, p := range expired {
			if s.rooms[r.ID] == nil {
				break // комната закрылась: остальные удерживаемые — в Remaining
			}
			events = s.removeAndClose(events, r, p, call.LeftLost, r.LostEndReason(), now)
		}
		out = append(out, s.result(r, events))
	}
	return out
}

// CloseAll — см. call.Store.
func (s *CallStore) CloseAll(reason call.EndReason, now time.Time) []call.Result {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]call.Result, 0, len(s.rooms))
	for _, r := range s.rooms {
		var lastUserID int64
		for _, p := range r.Peers {
			if !p.IsGuest {
				lastUserID = p.UserID
				break
			}
		}
		out = append(out, call.Result{Events: s.closeRoom(nil, r, lastUserID, reason, now)})
	}
	return out
}

// SetMedia — см. call.Store.
func (s *CallStore) SetMedia(conn call.ConnID, callID call.ID, muted, micAvailable bool) (call.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, p, err := s.connPeer(conn, callID)
	if err != nil {
		return call.Result{}, err
	}
	if p.Muted == muted && p.MicAvailable == micAvailable {
		return s.result(r, nil), nil
	}
	p = s.updatePeer(r, p.ID, func(p *call.Peer) {
		p.Muted = muted
		p.MicAvailable = micAvailable
	})
	return s.result(r, []call.Event{call.PeerUpdated{CallID: r.ID, Peer: p}}), nil
}

// StartScreen — см. call.Store.
func (s *CallStore) StartScreen(conn call.ConnID, callID call.ID) (call.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, p, err := s.connPeer(conn, callID)
	if err != nil {
		return call.Result{}, err
	}
	if r.ScreenPeerID == p.ID {
		return s.result(r, nil), nil
	}
	if err := r.StartScreen(p.ID); err != nil {
		return call.Result{}, err
	}
	return s.result(r, []call.Event{call.ScreenChanged{CallID: r.ID, PeerID: p.ID}}), nil
}

// StopScreen — см. call.Store.
func (s *CallStore) StopScreen(conn call.ConnID, callID call.ID) (call.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, p, err := s.connPeer(conn, callID)
	if err != nil {
		return call.Result{}, err
	}
	if !r.StopScreen(p.ID) {
		return s.result(r, nil), nil
	}
	return s.result(r, []call.Event{call.ScreenChanged{CallID: r.ID}}), nil
}

// AppendChat — см. call.Store.
func (s *CallStore) AppendChat(
	conn call.ConnID, callID call.ID, clientID call.ClientID, text string, now time.Time,
) (call.ChatResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r, p, err := s.connPeer(conn, callID)
	if err != nil {
		return call.ChatResult{}, err
	}
	if r.Kind != call.KindGroup {
		return call.ChatResult{}, call.ErrChatForbidden
	}
	if err := call.ValidateChatText(text); err != nil {
		return call.ChatResult{}, err
	}
	msg, added := r.Chat.Append(call.ChatMessage{
		PeerID:   p.ID,
		Name:     p.Name,
		IsGuest:  p.IsGuest,
		Kind:     call.ChatText,
		Text:     strings.TrimSpace(text),
		ClientID: clientID,
		SentAt:   now,
	})
	var events []call.Event
	if added {
		events = []call.Event{call.ChatMessageAdded{CallID: r.ID, Message: msg}}
	}
	return call.ChatResult{Result: s.result(r, events), Message: msg, Added: added}, nil
}

// Snapshot — см. call.Store.
func (s *CallStore) Snapshot(callID call.ID) (call.Snapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	r := s.rooms[callID]
	if r == nil {
		return call.Snapshot{}, false
	}
	return r.Snapshot(), true
}

// SnapshotByChat — см. call.Store.
func (s *CallStore) SnapshotByChat(chatID int64) (call.Snapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	id, ok := s.byChat[chatID]
	if !ok {
		return call.Snapshot{}, false
	}
	return s.rooms[id].Snapshot(), true
}

// ChatHistory — см. call.Store.
func (s *CallStore) ChatHistory(callID call.ID) []call.ChatMessage {
	s.mu.Lock()
	defer s.mu.Unlock()

	r := s.rooms[callID]
	if r == nil {
		return nil
	}
	return r.Chat.Items()
}

// Summaries — см. call.Store.
func (s *CallStore) Summaries(chatIDs []int64) []call.Summary {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out []call.Summary
	for _, chatID := range chatIDs {
		if id, ok := s.byChat[chatID]; ok && s.rooms[id].State == call.StateActive {
			out = append(out, s.rooms[id].Summary())
		}
	}
	return out
}

// Seat — см. call.Store.
func (s *CallStore) Seat(conn call.ConnID) (call.Seat, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, ok := s.byConn[conn]
	if !ok {
		return call.Seat{}, false
	}
	r := s.rooms[key.callID]
	p, _ := r.Peer(key.peerID)
	return call.Seat{CallID: r.ID, ChatID: r.ChatID, Peer: p}, true
}

// --- внутреннее; вызывается под s.mu ---

// lostBeforeAnswer — место p личного звонка r потеряло связь ещё до принятия
// вызова (и с тех пор не вернулось).
func lostBeforeAnswer(r *call.Room, p call.Peer) bool {
	return r.Kind == call.KindDirect && r.State == call.StateActive && !p.LostAt.IsZero() && p.LostAt.Before(r.ActiveSince)
}

// oldSeats — места, которые освобождает новый вход: место пользователя
// (withUser) и место соединения, без повторов.
func (s *CallStore) oldSeats(userID int64, withUser bool, conn call.ConnID) []seatKey {
	var out []seatKey
	if withUser {
		if key, ok := s.byUser[userID]; ok {
			out = append(out, key)
		}
	}
	if key, ok := s.byConn[conn]; ok && conn != "" && !containsSeat(out, key) {
		out = append(out, key)
	}
	return out
}

func containsSeat(keys []seatKey, k seatKey) bool {
	for _, key := range keys {
		if key == k {
			return true
		}
	}
	return false
}

// hasRoomFor сообщает, найдётся ли в r место с учётом освобождаемых в ней.
func (s *CallStore) hasRoomFor(r *call.Room, old []seatKey) bool {
	free := call.Capacity - r.Count()
	for _, key := range old {
		if key.callID == r.ID {
			free++
		}
	}
	return free > 0
}

// otherRooms — прежние места вне target.
func otherRooms(old []seatKey, target *call.Room) []seatKey {
	var out []seatKey
	for _, key := range old {
		if target == nil || key.callID != target.ID {
			out = append(out, key)
		}
	}
	return out
}

// leaveSeats освобождает места как обычный уход (PeerLeft{left} и правило
// закрытия комнаты). Два места могут быть в одной комнате (место
// пользователя и место соединения): если первый уход её закрыл, второе уже
// ушло вместе с ней в CallEnded.Remaining.
func (s *CallStore) leaveSeats(events []call.Event, keys []seatKey, now time.Time) []call.Event {
	for _, key := range keys {
		r := s.rooms[key.callID]
		if r == nil {
			continue
		}
		p, ok := r.Peer(key.peerID)
		if !ok {
			continue
		}
		events = s.removeAndClose(events, r, p, call.LeftByUser, r.LeaveEndReason(), now)
	}
	return events
}

// replaceInRoom освобождает старые места внутри r как замену
// (PeerLeft{replaced}); правило закрытия не проверяется — вход идёт следом.
func (s *CallStore) replaceInRoom(events []call.Event, old []seatKey, r *call.Room, now time.Time) []call.Event {
	for _, key := range old {
		if key.callID != r.ID {
			continue
		}
		p, _ := r.Peer(key.peerID)
		events = s.detach(events, r, p, call.LeftReplaced, now)
	}
	return events
}

// addPeer занимает место и индексирует его. Место заранее проверено.
func (s *CallStore) addPeer(r *call.Room, p call.Peer) {
	_ = r.Add(p) // место проверено hasRoomFor
	key := seatKey{r.ID, p.ID}
	if p.ConnID != "" {
		s.byConn[p.ConnID] = key
	}
	if !p.IsGuest {
		s.byUser[p.UserID] = key
	}
}

// detach освобождает место p в r без проверки закрытия: PeerLeft, снятие
// экрана, системная строка о госте (кроме замены места).
func (s *CallStore) detach(events []call.Event, r *call.Room, p call.Peer, reason call.LeftReason, now time.Time) []call.Event {
	_, screenStopped := r.Remove(p.ID)
	s.unindex(r.ID, p)
	events = append(events, call.PeerLeft{CallID: r.ID, ChatID: r.ChatID, Peer: p, Reason: reason})
	if screenStopped {
		events = append(events, call.ScreenChanged{CallID: r.ID})
	}
	if reason == call.LeftReplaced {
		// Замена места — не выход: системная строка не пишется.
		return events
	}
	return s.guestLine(events, r, p, call.ChatLeft, now)
}

// removeAndClose освобождает место и закрывает комнату по правилу
// Room.ShouldClose с причиной endReason.
func (s *CallStore) removeAndClose(
	events []call.Event, r *call.Room, p call.Peer, reason call.LeftReason, endReason call.EndReason, now time.Time,
) []call.Event {
	// Гость комнату не удерживает, поэтому его уход её не закрывает и
	// системная строка о нём не попадает в исчезающий чат.
	events = s.detach(events, r, p, reason, now)
	if !r.ShouldClose() {
		return events
	}
	ev := s.dropRoom(r, p.UserID, endReason, now)
	if lostBeforeAnswer(r, p) || slices.ContainsFunc(ev.Remaining, func(q call.Peer) bool { return lostBeforeAnswer(r, q) }) {
		// Вызов приняли, пока одно из мест было без связи, и оно так и не
		// вернулось (ушло по таймауту или второй положил трубку раньше):
		// разговора не было. Причина в кадре остаётся, длительности нет.
		ev.Missed, ev.MissedReason = true, call.EndCancelled
	}
	return append(events, ev)
}

// closeRoom удаляет комнату из всех индексов и добавляет CallEnded.
func (s *CallStore) closeRoom(events []call.Event, r *call.Room, lastUserID int64, reason call.EndReason, now time.Time) []call.Event {
	return append(events, s.dropRoom(r, lastUserID, reason, now))
}

// dropRoom удаляет комнату из всех индексов (места, чат, гостевая ссылка,
// неотвеченный вызов) и возвращает её CallEnded.
func (s *CallStore) dropRoom(r *call.Room, lastUserID int64, reason call.EndReason, now time.Time) call.CallEnded {
	remaining := append([]call.Peer(nil), r.Peers...)
	for _, p := range remaining {
		s.unindex(r.ID, p)
	}
	delete(s.rooms, r.ID)
	s.dropGuestLink(r)
	if s.byChat[r.ChatID] == r.ID {
		delete(s.byChat, r.ChatID)
	}
	s.dropRinging(r)
	return call.CallEnded{
		CallID:     r.ID,
		ChatID:     r.ChatID,
		Kind:       r.Kind,
		Reason:     reason,
		Duration:   r.Duration(now),
		LastUserID: lastUserID,
		Remaining:  remaining,
		CallerID:   r.CallerID,
		CalleeID:   r.CalleeID,
		Missed:     r.Ringing(),
		Ringing:    r.Ringing(),
	}
}

// unindex убирает ссылки индексов на место p комнаты callID.
func (s *CallStore) unindex(callID call.ID, p call.Peer) {
	key := seatKey{callID, p.ID}
	if p.ConnID != "" && s.byConn[p.ConnID] == key {
		delete(s.byConn, p.ConnID)
	}
	if !p.IsGuest && s.byUser[p.UserID] == key {
		delete(s.byUser, p.UserID)
	}
}

// guestLine пишет в чат звонка системную строку о входе или выходе гостя.
func (s *CallStore) guestLine(events []call.Event, r *call.Room, p call.Peer, ev call.ChatEvent, now time.Time) []call.Event {
	if !p.IsGuest {
		return events
	}
	msg, _ := r.Chat.Append(call.ChatMessage{
		PeerID: p.ID, Name: p.Name, IsGuest: true, Kind: call.ChatSystem, Event: ev, SentAt: now,
	})
	return append(events, call.ChatMessageAdded{CallID: r.ID, Message: msg})
}

// connPeer находит место соединения conn в комнате callID.
func (s *CallStore) connPeer(conn call.ConnID, callID call.ID) (*call.Room, call.Peer, error) {
	r := s.rooms[callID]
	if r == nil {
		return nil, call.Peer{}, call.ErrCallNotFound
	}
	key, ok := s.byConn[conn]
	if !ok || key.callID != callID {
		return nil, call.Peer{}, call.ErrNotInCall
	}
	p, _ := r.Peer(key.peerID)
	return r, p, nil
}

// updatePeer меняет место в комнате и возвращает его копию.
func (s *CallStore) updatePeer(r *call.Room, id call.PeerID, fn func(*call.Peer)) call.Peer {
	for i := range r.Peers {
		if r.Peers[i].ID == id {
			fn(&r.Peers[i])
			return r.Peers[i]
		}
	}
	return call.Peer{}
}

// result — Result со снимком r, если комната ещё существует.
func (s *CallStore) result(r *call.Room, events []call.Event) call.Result {
	res := call.Result{Events: events}
	if s.rooms[r.ID] == r {
		snap := r.Snapshot()
		res.Room = &snap
	}
	return res
}

func (s *CallStore) joinResult(r *call.Room, self call.Peer, events []call.Event) call.JoinResult {
	var chat []call.ChatMessage
	if r.Kind == call.KindGroup {
		chat = r.Chat.Items()
	}
	return call.JoinResult{Result: s.result(r, events), Self: self, Chat: chat}
}
