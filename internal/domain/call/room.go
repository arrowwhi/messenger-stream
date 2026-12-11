package call

import "time"

// Room — комната звонка в памяти процесса. Не потокобезопасна: доступ
// синхронизирует владелец (repository/memory, usecase call).
type Room struct {
	ID     ID
	ChatID int64
	Kind   Kind
	State  State
	// Title — название группы (для гостей); у личного звонка пустое.
	Title string
	// StartedAt — создание комнаты; ActiveSince — переход в active (для группы
	// совпадает со StartedAt). Длительность разговора считается от ActiveSince.
	StartedAt   time.Time
	ActiveSince time.Time
	// Peers — занятые места в порядке входа.
	Peers []Peer
	// ScreenPeerID — кто показывает экран; пусто — никто.
	ScreenPeerID PeerID
	// GuestLink — nil, если ссылки нет (в личном звонке её не бывает).
	GuestLink *GuestLink
	// Chat — временный чат звонка.
	Chat ChatLog
}

// Count — занятые места, включая переподключающихся.
func (r *Room) Count() int { return len(r.Peers) }

// ConversationStart — начало разговора для таймера: ActiveSince, а пока вызов
// не принят (или ActiveSince не задан) — StartedAt.
func (r *Room) ConversationStart() time.Time {
	if r.State == StateActive && !r.ActiveSince.IsZero() {
		return r.ActiveSince
	}
	return r.StartedAt
}

// Full сообщает, что свободных мест нет.
func (r *Room) Full() bool { return len(r.Peers) >= Capacity }

// Peer находит участника по месту.
func (r *Room) Peer(id PeerID) (Peer, bool) {
	for _, p := range r.Peers {
		if p.ID == id {
			return p, true
		}
	}
	return Peer{}, false
}

// PeerByUser находит место пользователя (один человек — одно место).
func (r *Room) PeerByUser(userID int64) (Peer, bool) {
	for _, p := range r.Peers {
		if !p.IsGuest && p.UserID == userID {
			return p, true
		}
	}
	return Peer{}, false
}

// HasUsers сообщает, остался ли в комнате хоть один пользователь: гости одни
// комнату не удерживают.
func (r *Room) HasUsers() bool {
	for _, p := range r.Peers {
		if !p.IsGuest {
			return true
		}
	}
	return false
}

// HasGuests сообщает, есть ли в комнате гости (тогда клиенты показывают вкладку
// «Чат звонка»).
func (r *Room) HasGuests() bool {
	for _, p := range r.Peers {
		if p.IsGuest {
			return true
		}
	}
	return false
}

// Add занимает место. Тот же пользователь, вошедший повторно, должен быть
// сначала убран (Remove с LeftReplaced) — место не удваивается.
func (r *Room) Add(p Peer) error {
	if r.Full() {
		return ErrRoomFull
	}
	r.Peers = append(r.Peers, p)
	return nil
}

// Remove освобождает место; показ экрана уходящего снимается автоматически.
// screenStopped — показ был и снят (нужно разослать call.screen с null).
func (r *Room) Remove(id PeerID) (removed, screenStopped bool) {
	for i, p := range r.Peers {
		if p.ID != id {
			continue
		}
		r.Peers = append(r.Peers[:i], r.Peers[i+1:]...)
		if r.ScreenPeerID == id {
			r.ScreenPeerID = ""
			screenStopped = true
		}
		return true, screenStopped
	}
	return false, false
}

// StartScreen отдаёт экран участнику. Повторный старт тем же — не ошибка.
func (r *Room) StartScreen(id PeerID) error {
	p, ok := r.Peer(id)
	switch {
	case !ok:
		return ErrNotInCall
	case p.IsGuest:
		return ErrGuestScreen
	case r.ScreenPeerID != "" && r.ScreenPeerID != id:
		return ErrScreenBusy
	}
	r.ScreenPeerID = id
	return nil
}

// StopScreen снимает показ, если его ведёт этот участник.
func (r *Room) StopScreen(id PeerID) bool {
	if r.ScreenPeerID != id || id == "" {
		return false
	}
	r.ScreenPeerID = ""
	return true
}

// Duration — длительность разговора к моменту now от ConversationStart
// (0, если разговор не начался: комната не active).
func (r *Room) Duration(now time.Time) time.Duration {
	if r.State != StateActive {
		return 0
	}
	start := r.ConversationStart()
	if start.IsZero() || now.Before(start) {
		return 0
	}
	return now.Sub(start)
}

// Summary — сводка для участников чата.
func (r *Room) Summary() Summary {
	participants := make([]Participant, 0, len(r.Peers))
	for _, p := range r.Peers {
		participants = append(participants, Participant{
			PeerID: p.ID, UserID: p.UserID, Name: p.Name, IsGuest: p.IsGuest,
		})
	}
	return Summary{
		CallID:       r.ID,
		ChatID:       r.ChatID,
		Kind:         r.Kind,
		Participants: participants,
		StartedAt:    r.ConversationStart(),
	}
}
