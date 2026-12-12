package chat_test

import (
	"errors"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
)

func TestAddCallRecord(t *testing.T) {
	ended := chat.SystemEvent{Type: chat.EventCallEnded, DurationSec: 75}

	t.Run("group: message.new to members", func(t *testing.T) {
		e := newEnv(t)
		sys := chat.Message{ID: 101, ChatID: chatID, AuthorID: boris, Kind: chat.KindSystem, System: &ended}
		gomock.InOrder(
			e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil),
			e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, boris, ended).Return(sys, nil),
			e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris, vera}, nil),
		)
		if err := e.svc.AddCallRecord(ctxTest, chatID, boris, ended); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, []published{
			{"ToUsers", []int64{anna, boris, vera}, chat.MessageNew{Message: sys}},
		})
	})
	t.Run("hidden direct chat is revealed first", func(t *testing.T) {
		e := newEnv(t)
		missed := chat.SystemEvent{Type: chat.EventCallMissed, MissedReason: chat.MissedNoAnswer}
		empty := direct
		empty.LastMessageID = 0
		sys := chat.Message{ID: 1, ChatID: chatID, AuthorID: anna, Kind: chat.KindSystem, System: &missed}
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(empty, nil)
		e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, anna, missed).Return(sys, nil)
		e.members.EXPECT().IDs(gomock.Any(), chatID).Return([]int64{anna, boris}, nil)
		e.expectViews(direct, boris)
		if err := e.svc.AddCallRecord(ctxTest, chatID, anna, missed); err != nil {
			t.Fatal(err)
		}
		wantLog(t, e.log, []published{
			{"ToUser", []int64{boris}, chat.ChatCreated{View: view(direct, boris), ViewerID: boris}},
			{"ToUsers", []int64{anna, boris}, chat.MessageNew{Message: sys}},
			{"ContactsChanged", []int64{anna, boris}, nil},
		})
	})
	t.Run("not a call record", func(t *testing.T) {
		e := newEnv(t)
		if err := e.svc.AddCallRecord(ctxTest, chatID, anna, chat.SystemEvent{Type: chat.EventGroupRenamed}); err == nil {
			t.Fatal("want error")
		}
	})
	t.Run("insert fails: nothing published", func(t *testing.T) {
		e := newEnv(t)
		e.chats.EXPECT().GetForUpdate(gomock.Any(), chatID).Return(group, nil)
		e.messages.EXPECT().InsertSystem(gomock.Any(), chatID, boris, ended).Return(chat.Message{}, errDB)
		if err := e.svc.AddCallRecord(ctxTest, chatID, boris, ended); !errors.Is(err, errDB) {
			t.Fatalf("err = %v, want errDB", err)
		}
		wantLog(t, e.log, nil)
	})
}
