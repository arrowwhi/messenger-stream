package call

// События рассылки, которых нет среди событий хранилища (events.go): их
// собирает сигнализация (usecase call), транспорт переводит в кадры
// (transport/ws/converter). Все — realtime.Event.

// SignalKind — вид сигнала WebRTC в call.signal.
type SignalKind string

const (
	// SignalDescription — SDP (offer/answer).
	SignalDescription SignalKind = "description"
	// SignalCandidate — ICE-кандидат (или null — кандидаты закончились).
	SignalCandidate SignalKind = "candidate"
)

// Valid сообщает, что вид сигнала известен протоколу.
func (k SignalKind) Valid() bool { return k == SignalDescription || k == SignalCandidate }

// StateView — call.state глазами получателя Self: полное состояние комнаты
// при входе. Chat — копия чата звонка (в личном звонке пуста); ForGuest —
// получатель гость (гостевая ссылка ему не показывается). Кадр уходит одному
// соединению, поэтому большой чат кодируется один раз.
type StateView struct {
	Room     Snapshot
	Self     PeerID
	Chat     []ChatMessage
	ForGuest bool
}

// SummaryChanged — call.summary участникам чата: состав звонка изменился;
// Summary == nil — звонок в чате закончился.
type SummaryChanged struct {
	ChatID  int64
	Summary *Summary
}

// Signal — call.signal адресату: данные WebRTC от места From. Data — как
// прислал отправитель (JSON-объект или null); сервер их не разбирает.
type Signal struct {
	CallID ID
	From   PeerID
	Kind   SignalKind
	Data   []byte
}

// RealtimeEvent — маркер realtime.Event: call.state.
func (StateView) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event: call.summary.
func (SummaryChanged) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event: call.signal.
func (Signal) RealtimeEvent() {}

// Peer находит участника снимка по месту.
func (s Snapshot) Peer(id PeerID) (Peer, bool) {
	for _, p := range s.Peers {
		if p.ID == id {
			return p, true
		}
	}
	return Peer{}, false
}

// Conns — соединения занятых мест снимка (удерживаемые после обрыва — без
// соединения — пропускаются).
func (s Snapshot) Conns() []ConnID { return PeerConns(s.Peers) }

// PeerConns — соединения перечисленных мест без пустых.
func PeerConns(peers []Peer) []ConnID {
	out := make([]ConnID, 0, len(peers))
	for _, p := range peers {
		if p.ConnID != "" {
			out = append(out, p.ConnID)
		}
	}
	return out
}

// HasConversation сообщает, что разговор состоялся и звонок можно записать
// в чат как call_ended (с длительностью): трубку положили (hangup) или
// комната закрылась (ended), и это не неотвеченный вызов. Несостоявшийся
// личный вызов (Missed: declined, no_answer, busy, cancelled, а при остановке
// сервера и ended) — это call_missed.
func (e CallEnded) HasConversation() bool {
	return !e.Missed && (e.Reason == EndHangup || e.Reason == EndEnded)
}
