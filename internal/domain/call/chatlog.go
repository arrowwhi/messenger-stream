package call

import "time"

// ChatMessageKind — вид сообщения чата звонка.
type ChatMessageKind string

const (
	ChatText   ChatMessageKind = "text"
	ChatSystem ChatMessageKind = "system"
)

// ChatEvent — системная строка чата звонка.
type ChatEvent string

const (
	ChatJoined ChatEvent = "joined"
	ChatLeft   ChatEvent = "left"
)

// ClientID — UUID, который клиент присваивает сообщению чата звонка до
// отправки (`call.chat.send.client_id`); по нему отсекается повтор.
type ClientID [16]byte

// IsZero — идентификатор не задан (системные строки).
func (id ClientID) IsZero() bool { return id == ClientID{} }

// ChatMessage — сообщение временного чата звонка.
type ChatMessage struct {
	// ID — порядковый номер в комнате с 1; присваивает ChatLog.Append.
	ID      int64
	PeerID  PeerID
	Name    string
	IsGuest bool
	Kind    ChatMessageKind
	// Event — у системных; у текстовых пусто.
	Event ChatEvent
	// Text — у текстовых; у системных пусто.
	Text string
	// ClientID — у текстовых от клиента; у системных пусто.
	ClientID ClientID
	SentAt   time.Time
}

// ChatLog — кольцевой буфер последних ChatHistorySize сообщений чата звонка.
// Нулевое значение готово к работе.
type ChatLog struct {
	buf    []ChatMessage
	start  int
	lastID int64
}

// Append присваивает сообщению следующий номер, сохраняет его (вытесняя самое
// старое при переполнении) и возвращает сохранённое с added = true.
//
// Идемпотентность: если в буфере уже есть сообщение того же места (PeerID) с
// тем же непустым ClientID, новое не сохраняется — возвращается прежнее с
// added = false (рассылать его повторно не нужно, только ack). Повтор,
// пришедший после вытеснения оригинала из буфера, не распознаётся.
func (l *ChatLog) Append(m ChatMessage) (saved ChatMessage, added bool) {
	if !m.ClientID.IsZero() {
		if prev, ok := l.find(m.PeerID, m.ClientID); ok {
			return prev, false
		}
	}
	l.lastID++
	m.ID = l.lastID
	if len(l.buf) < ChatHistorySize {
		l.buf = append(l.buf, m)
		return m, true
	}
	l.buf[l.start] = m
	l.start = (l.start + 1) % ChatHistorySize
	return m, true
}

// find ищет в буфере сообщение места peer с идентификатором id.
func (l *ChatLog) find(peer PeerID, id ClientID) (ChatMessage, bool) {
	for _, m := range l.buf {
		if m.PeerID == peer && m.ClientID == id {
			return m, true
		}
	}
	return ChatMessage{}, false
}

// Items возвращает сохранённые сообщения по возрастанию номера (копия).
func (l *ChatLog) Items() []ChatMessage {
	out := make([]ChatMessage, 0, len(l.buf))
	out = append(out, l.buf[l.start:]...)
	out = append(out, l.buf[:l.start]...)
	return out
}

// Len — сколько сообщений хранится.
func (l *ChatLog) Len() int { return len(l.buf) }
