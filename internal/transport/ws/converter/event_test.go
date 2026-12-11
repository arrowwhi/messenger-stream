package converter_test

import (
	"encoding/json"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/presence"
	"github.com/arrowwhi/messenger-stream/internal/domain/realtime"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	httpdto "github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// encodeAny переводит событие в кадр и проверяет его по схеме протокола.
func encodeAny(t *testing.T, e realtime.Event, def string) []byte {
	t.Helper()
	typ, payload, err := converter.Event(e)
	if err != nil {
		t.Fatalf("Event(%T): %v", e, err)
	}
	frame, err := dto.Encode(typ, payload)
	if err != nil {
		t.Fatalf("Encode(%s): %v", typ, err)
	}
	schematest.ValidateJSON(t, "ws/protocol.yaml#/definitions/"+def, frame)
	return frame
}

func payloadOf(t *testing.T, frame []byte, out any) {
	t.Helper()
	var env struct {
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(frame, &env); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(env.Payload, out); err != nil {
		t.Fatal(err)
	}
}

func TestEventChat(t *testing.T) {
	text := chat.Message{ID: 501, ChatID: 10, AuthorID: 1, Kind: chat.KindText, Text: "Привет", CreatedAt: t0}
	sys := chat.Message{
		ID: 502, ChatID: 10, AuthorID: 1, Kind: chat.KindSystem, CreatedAt: t0,
		System: &chat.SystemEvent{Type: chat.EventMembersAdded, UserIDs: []int64{3, 4}},
	}
	encodeAny(t, chat.MessageNew{Message: text}, "ServerMessageNew")
	encodeAny(t, chat.MessageNew{Message: sys}, "ServerMessageNew")

	encodeAny(t, chat.ChatRead{ChatID: 10, UserID: 2, LastReadMessageID: 501}, "ServerChatRead")
	encodeAny(t, chat.ChatRemoved{ChatID: 10}, "ServerChatRemoved")

	group := chat.View{
		Chat:        chat.Chat{ID: 10, Type: chat.TypeGroup, Title: "Друзья", OwnerID: 1, LastMessageID: 501, CreatedAt: t0},
		MemberCount: 3, LastMessage: &text, UnreadCount: 1, MyLastReadMessageID: 500,
	}
	frame := encodeAny(t, chat.ChatCreated{View: group, ViewerID: 2}, "ServerChatCreated")
	var created dto.ChatPayload
	payloadOf(t, frame, &created)
	if created.Chat.Id != 10 || created.Chat.UnreadCount != 1 || created.Chat.Call != nil {
		t.Errorf("chat.created = %+v", created.Chat)
	}
	direct := chat.View{
		Chat: chat.Chat{ID: 11, Type: chat.TypeDirect, OwnerID: 1, DirectUserLo: 1, DirectUserHi: 2, CreatedAt: t0},
		Peer: &user.User{ID: 1, Login: "anna", Name: "Анна"}, MemberCount: 2,
	}
	encodeAny(t, chat.ChatUpdated{View: direct, ViewerID: 2}, "ServerChatUpdated")
}

// mine у message.reaction — для получателя события.
func TestEventReactionMinePerViewer(t *testing.T) {
	groups := []chat.ReactionGroup{{Emoji: chat.EmojiFire, UserIDs: []int64{2, 3}}, {Emoji: chat.EmojiHeart, UserIDs: []int64{1}}}
	mine := func(viewer int64) []bool {
		frame := encodeAny(t, chat.MessageReaction{ChatID: 10, MessageID: 501, Reactions: groups, ViewerID: viewer}, "ServerMessageReaction")
		var p httpdto.MessageReactions
		payloadOf(t, frame, &p)
		out := make([]bool, 0, len(p.Reactions))
		for _, r := range p.Reactions {
			out = append(out, r.Mine)
		}
		return out
	}
	if got := mine(1); len(got) != 2 || got[0] || !got[1] {
		t.Errorf("viewer 1 mine = %v, want [false true]", got)
	}
	if got := mine(3); len(got) != 2 || !got[0] || got[1] {
		t.Errorf("viewer 3 mine = %v, want [true false]", got)
	}
}

func TestEventChatBadSystemMessage(t *testing.T) {
	// Системное без содержимого — ошибка, а не кадр.
	if _, _, err := converter.Event(chat.MessageNew{Message: chat.Message{ID: 1, Kind: chat.KindSystem}}); err == nil {
		t.Error("system message without event must fail")
	}
}

// Присутствие: last_seen_at только у того, кто не в сети; пустой снимок — [].
func TestEventPresence(t *testing.T) {
	frame := encodeAny(t, presence.Changed{Status: presence.Status{UserID: 2, Online: true, LastSeenAt: t0}}, "ServerPresenceChanged")
	var on dto.PresenceUser
	payloadOf(t, frame, &on)
	if on.UserID != 2 || !on.Online || on.LastSeenAt != nil {
		t.Errorf("online = %+v", on)
	}
	frame = encodeAny(t, presence.Changed{Status: presence.Status{UserID: 2, LastSeenAt: t0}}, "ServerPresenceChanged")
	var off dto.PresenceUser
	payloadOf(t, frame, &off)
	if off.Online || off.LastSeenAt == nil || !off.LastSeenAt.Equal(t0) {
		t.Errorf("offline = %+v", off)
	}

	frame = encodeAny(t, presence.Snapshot{}, "ServerPresenceSnapshot")
	var empty dto.PresenceSnapshotPayload
	payloadOf(t, frame, &empty)
	if empty.Users == nil || len(empty.Users) != 0 {
		t.Errorf("empty snapshot = %+v", empty)
	}
	encodeAny(t, presence.Snapshot{Users: []presence.Status{{UserID: 2, Online: true}, {UserID: 3}, {UserID: 4, LastSeenAt: t0}}}, "ServerPresenceSnapshot")
}
