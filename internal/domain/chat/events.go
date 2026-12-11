package chat

// События переписки для рассылки в реальном времени (realtime.Event; кадры
// протокола — api/ws/protocol.yaml, перевод — transport/ws/converter).
// Сценарии публикуют их только после фиксации транзакции.
//
// События «глазами получателя» (ChatCreated, ChatUpdated, MessageReaction)
// несут данные, уже вычисленные для конкретного получателя, и отправляются
// каждому отдельно; остальные одинаковы для всех и кодируются один раз.

// MessageNew — новое сообщение в чате (текстовое или системное): message.new.
// Реакций у нового сообщения нет, поэтому оно одинаково для всех получателей.
type MessageNew struct {
	Message Message
}

// MessageReaction — реакции сообщения изменились: message.reaction. Reactions —
// все реакции сообщения после изменения; ViewerID — получатель (для mine).
type MessageReaction struct {
	ChatID    int64
	MessageID int64
	Reactions []ReactionGroup
	ViewerID  int64
}

// ChatRead — указатель прочтения участника вырос: chat.read.
type ChatRead struct {
	ChatID            int64
	UserID            int64
	LastReadMessageID int64
}

// ChatCreated — чат появился у получателя ViewerID: chat.created. View —
// чат глазами получателя.
type ChatCreated struct {
	View     View
	ViewerID int64
}

// ChatUpdated — изменились название, владелец или состав группы: chat.updated.
// View — чат глазами получателя ViewerID.
type ChatUpdated struct {
	View     View
	ViewerID int64
}

// ChatRemoved — получателя больше нет в группе: chat.removed.
type ChatRemoved struct {
	ChatID int64
}

// RealtimeEvent — маркер realtime.Event.
func (MessageNew) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event.
func (MessageReaction) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event.
func (ChatRead) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event.
func (ChatCreated) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event.
func (ChatUpdated) RealtimeEvent() {}

// RealtimeEvent — маркер realtime.Event.
func (ChatRemoved) RealtimeEvent() {}
