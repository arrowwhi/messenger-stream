//go:build integration

package postgres

import "github.com/arrowwhi/messenger-stream/internal/domain/chat"

// Тексты запросов переписки для теста планов (chat_explain_integration_test.go):
// тест во внешнем пакете берёт их отсюда, чтобы не расходиться с репозиторием.

// ChatListViewsSQL — запрос страницы списка чатов.
func ChatListViewsSQL(userID int64, after *chat.ListCursor, limit int) (string, []any) {
	return chatListViewsSQL(userID, after, limit)
}

// ChatGetViewSQL — запрос одного чата глазами участника.
func ChatGetViewSQL(chatID, userID int64) (string, []any) {
	return chatGetViewSQL(chatID, userID)
}

// ChatHistorySQL — запрос страницы истории.
func ChatHistorySQL(chatID int64, q chat.HistoryQuery) (string, []any, error) {
	p, err := chatPlanHistory(q)
	if err != nil {
		return "", nil, err
	}
	return chatHistorySQL(chatID, p)
}

// ChatHasBeforeSQL — признак более ранних сообщений для режима after.
const ChatHasBeforeSQL = chatHasBeforeSQL

// ChatReactionsSQL — реакции пачки сообщений.
func ChatReactionsSQL(messageIDs []int64) (string, []any, error) {
	return chatReactionsSQL(messageIDs)
}

// SetChatHistoryTestHook задаёт функцию, которую History вызывает перед первым
// запросом; nil снимает её.
func SetChatHistoryTestHook(fn func()) {
	chatHistoryTestHook = fn
}
