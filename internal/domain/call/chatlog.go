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
	Text   string
	SentAt time.Time
}

// ChatLog — кольцевой буфер последних ChatHistorySize сообщений чата звонка.
// Нулевое значение готово к работе.
type ChatLog struct {
	buf    []ChatMessage
	start  int
	lastID int64
}

// Append присваивает сообщению следующий номер, сохраняет его (вытесняя самое
// старое при переполнении) и возвращает сохранённое.
func (l *ChatLog) Append(m ChatMessage) ChatMessage {
	l.lastID++
	m.ID = l.lastID
	if len(l.buf) < ChatHistorySize {
		l.buf = append(l.buf, m)
		return m
	}
	l.buf[l.start] = m
	l.start = (l.start + 1) % ChatHistorySize
	return m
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
