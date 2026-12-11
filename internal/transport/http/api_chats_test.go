package http

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
)

var (
	borisU    = user.User{ID: 2, Login: "boris", Name: "Борис", CreatedAt: apiNow}
	chatGroup = chat.Chat{ID: 10, Type: chat.TypeGroup, Title: "Друзья", OwnerID: 1, CreatedAt: apiNow}
	chatMsg   = chat.Message{ID: 101, ChatID: 10, AuthorID: 1, Kind: chat.KindText, Text: "Привет", CreatedAt: apiNow}
)

// fakeChats — сценарии переписки: запоминает вызванную операцию и отвечает
// заготовкой или ошибкой err.
type fakeChats struct {
	called  string
	err     error
	created bool
	query   chat.HistoryQuery
	send    chatuc.SendInput
}

func (f *fakeChats) view() chat.View {
	return chat.View{Chat: chatGroup, MemberCount: 2, LastMessage: &chatMsg}
}

func (f *fakeChats) members() []chat.MemberProfile {
	return []chat.MemberProfile{{User: annaU, IsOwner: true, JoinedAt: apiNow}, {User: borisU, JoinedAt: apiNow}}
}

func (f *fakeChats) reactions() chatuc.MessageReactions {
	return chatuc.MessageReactions{ChatID: 10, MessageID: 101, Reactions: []chat.ReactionGroup{{Emoji: chat.EmojiFire, UserIDs: []int64{1}}}}
}

func (f *fakeChats) ListChats(context.Context, int64, int, string) (chatuc.ChatPage, error) {
	f.called = "ListChats"
	return chatuc.ChatPage{Items: []chat.View{f.view()}, NextCursor: "next"}, f.err
}

func (f *fakeChats) OpenDirect(context.Context, int64, int64) (chat.View, bool, error) {
	f.called = "OpenDirect"
	v := chat.View{Chat: chat.Chat{ID: 11, Type: chat.TypeDirect, OwnerID: 1, CreatedAt: apiNow}, Peer: &borisU, MemberCount: 2}
	return v, f.created, f.err
}

func (f *fakeChats) CreateGroup(context.Context, int64, string, []int64) (chat.View, error) {
	f.called = "CreateGroup"
	return f.view(), f.err
}

func (f *fakeChats) GetChat(context.Context, int64, int64) (chat.View, error) {
	f.called = "GetChat"
	return f.view(), f.err
}

func (f *fakeChats) Rename(context.Context, int64, int64, string) (chat.View, error) {
	f.called = "Rename"
	return f.view(), f.err
}

func (f *fakeChats) Members(context.Context, int64, int64) ([]chat.MemberProfile, error) {
	f.called = "Members"
	return f.members(), f.err
}

func (f *fakeChats) AddMembers(context.Context, int64, int64, []int64) ([]chat.MemberProfile, error) {
	f.called = "AddMembers"
	return f.members(), f.err
}

func (f *fakeChats) RemoveMember(context.Context, int64, int64, int64) error {
	f.called = "RemoveMember"
	return f.err
}

func (f *fakeChats) TransferOwnership(context.Context, int64, int64, int64) (chat.View, error) {
	f.called = "TransferOwnership"
	return f.view(), f.err
}

func (f *fakeChats) History(_ context.Context, _, _ int64, q chat.HistoryQuery) (chat.HistoryPage, error) {
	f.called = "History"
	f.query = q
	return chat.HistoryPage{Items: []chat.Message{chatMsg}, HasMoreBefore: true}, f.err
}

func (f *fakeChats) Send(_ context.Context, _ int64, in chatuc.SendInput) (chat.Message, bool, error) {
	f.called = "Send"
	f.send = in
	return chatMsg, f.created, f.err
}

func (f *fakeChats) MarkRead(context.Context, int64, int64, int64) error {
	f.called = "MarkRead"
	return f.err
}

func (f *fakeChats) SetReaction(context.Context, int64, int64, chat.Emoji) (chatuc.MessageReactions, error) {
	f.called = "SetReaction"
	return f.reactions(), f.err
}

func (f *fakeChats) RemoveReaction(context.Context, int64, int64) (chatuc.MessageReactions, error) {
	f.called = "RemoveReaction"
	return f.reactions(), f.err
}

// TestAPI_ChatOperations — все операции переписки дошли до сценария (не 501),
// ответ — нужный статус и тело по схеме контракта.
func TestAPI_ChatOperations(t *testing.T) {
	tests := []struct {
		method, target, body string
		created              bool
		wantCall             string
		status               int
		schema               string
	}{
		{http.MethodGet, "/api/chats?limit=10", "", false, "ListChats", 200, "openapi.yaml#/components/schemas/ChatList"},
		{http.MethodPost, "/api/chats/direct", `{"user_id":2}`, false, "OpenDirect", 200, "schemas/Chat.yaml"},
		{http.MethodPost, "/api/chats/direct", `{"user_id":2}`, true, "OpenDirect", 201, "schemas/Chat.yaml"},
		{http.MethodPost, "/api/chats/group", `{"title":"Друзья","member_ids":[2]}`, false, "CreateGroup", 201, "schemas/Chat.yaml"},
		{http.MethodGet, "/api/chats/10", "", false, "GetChat", 200, "schemas/Chat.yaml"},
		{http.MethodPatch, "/api/chats/10", `{"title":"Новое"}`, false, "Rename", 200, "schemas/Chat.yaml"},
		{http.MethodGet, "/api/chats/10/members", "", false, "Members", 200, "openapi.yaml#/components/schemas/MemberList"},
		{http.MethodPost, "/api/chats/10/members", `{"user_ids":[3]}`, false, "AddMembers", 200, "openapi.yaml#/components/schemas/MemberList"},
		{http.MethodDelete, "/api/chats/10/members/2", "", false, "RemoveMember", 204, ""},
		{http.MethodPost, "/api/chats/10/owner", `{"user_id":2}`, false, "TransferOwnership", 200, "schemas/Chat.yaml"},
		{http.MethodGet, "/api/chats/10/messages?around=5&limit=20", "", false, "History", 200, "openapi.yaml#/components/schemas/MessagePage"},
		{http.MethodPost, "/api/chats/10/messages", `{"client_id":"3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11","text":"Привет"}`, true, "Send", 201, "schemas/Message.yaml"},
		{http.MethodPost, "/api/chats/10/messages", `{"client_id":"3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11","text":"Привет"}`, false, "Send", 200, "schemas/Message.yaml"},
		{http.MethodPost, "/api/chats/10/read", `{"message_id":101}`, false, "MarkRead", 204, ""},
		{http.MethodPut, "/api/messages/101/reaction", `{"emoji":"🔥"}`, false, "SetReaction", 200, "schemas/MessageReactions.yaml"},
		{http.MethodDelete, "/api/messages/101/reaction", "", false, "RemoveReaction", 200, "schemas/MessageReactions.yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			f := &fakeChats{created: tt.created}
			h := newAPIHandler(t, &fakeAuth{}, APIDeps{Chats: f})
			rec := do(h, call{method: tt.method, target: tt.target, body: tt.body, token: goodToken})
			if rec.Code != tt.status || f.called != tt.wantCall {
				t.Fatalf("status %d, call %q; want %d, %q; body %s", rec.Code, f.called, tt.status, tt.wantCall, rec.Body.String())
			}
			if tt.schema != "" {
				schematest.ValidateJSON(t, tt.schema, rec.Body.Bytes())
			}
		})
	}
}

func TestAPI_ChatErrors(t *testing.T) {
	tests := []struct {
		name         string
		err          error
		method       string
		target, body string
		status       int
		code         string
		fields       map[string]any
	}{
		{"not a member", chat.ErrChatNotFound, http.MethodGet, "/api/chats/10", "", 404, "not_found", nil},
		{"not the owner", chatuc.ErrForbidden, http.MethodPatch, "/api/chats/10", `{"title":"x"}`, 403, "forbidden", nil},
		{"direct chat", chat.ErrGroupOnly, http.MethodPost, "/api/chats/10/members", `{"user_ids":[3]}`, 422, "group_only", nil},
		{"owner leaves", chat.ErrOwnerMustTransfer, http.MethodDelete, "/api/chats/10/members/1", "", 409, "owner_must_transfer", nil},
		{
			"client_id reused", chat.ErrIdempotencyConflict, http.MethodPost, "/api/chats/10/messages",
			`{"client_id":"3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11","text":"x"}`, 409, "idempotency_conflict", nil,
		},
		{"system message", chatuc.ErrMessageIsSystem, http.MethodPut, "/api/messages/101/reaction", `{"emoji":"🔥"}`, 422, "message_is_system", nil},
		{"no message", chat.ErrMessageNotFound, http.MethodDelete, "/api/messages/101/reaction", "", 404, "not_found", nil},
		{
			"self chat", chat.FieldError("user_id", field.ErrSelf), http.MethodPost, "/api/chats/direct", `{"user_id":1}`,
			422, "validation_failed",
			map[string]any{"user_id": "self"},
		},
		{
			"unknown users", chat.FieldError("user_ids", field.ErrNotFound), http.MethodPost, "/api/chats/10/members", `{"user_ids":[99]}`,
			422, "validation_failed",
			map[string]any{"user_ids": "not_found"},
		},
		{
			"new owner not a member", chat.FieldError("user_id", field.ErrNotMember), http.MethodPost, "/api/chats/10/owner", `{"user_id":9}`,
			422, "validation_failed",
			map[string]any{"user_id": "not_member"},
		},
		{"two cursors", chatuc.ErrCursorConflict, http.MethodGet, "/api/chats/10/messages?before=5&after=1", "", 400, "bad_request", nil},
		{"broken cursor", chatuc.ErrInvalidCursor, http.MethodGet, "/api/chats?cursor=xx", "", 400, "bad_request", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newAPIHandler(t, &fakeAuth{}, APIDeps{Chats: &fakeChats{err: tt.err}})
			body := expectError(t, do(h, call{method: tt.method, target: tt.target, body: tt.body, token: goodToken}), tt.status, tt.code)
			if tt.fields != nil {
				raw, _ := json.Marshal(body["fields"])
				want, _ := json.Marshal(tt.fields)
				if string(raw) != string(want) {
					t.Errorf("fields %s, want %s", raw, want)
				}
			}
		})
	}
}

func TestAPI_ChatParamsChecked(t *testing.T) {
	for _, c := range []call{
		{method: http.MethodGet, target: "/api/chats/10/messages?before=0"},
		{method: http.MethodGet, target: "/api/chats/10/messages?after=-1"},
		{method: http.MethodGet, target: "/api/chats/10/messages?limit=101"},
		{method: http.MethodGet, target: "/api/chats/0"},
		{method: http.MethodPost, target: "/api/chats/10/members", body: `{"user_ids":[]}`},
		{method: http.MethodPost, target: "/api/chats/10/read", body: `{"message_id":0}`},
		{method: http.MethodPost, target: "/api/chats/direct", body: `{"user_id":"x"}`},
	} {
		f := &fakeChats{}
		h := newAPIHandler(t, &fakeAuth{}, APIDeps{Chats: f})
		c.token = goodToken
		expectError(t, do(h, c), http.StatusBadRequest, "bad_request")
		if f.called != "" {
			t.Errorf("%s %s reached the service", c.method, c.target)
		}
	}
	// Курсоры доходят до сценария как есть: он сам отвечает за взаимоисключение.
	f := &fakeChats{}
	h := newAPIHandler(t, &fakeAuth{}, APIDeps{Chats: f})
	do(h, call{method: http.MethodGet, target: "/api/chats/10/messages?after=0", token: goodToken})
	if f.query.After == nil || *f.query.After != 0 || f.query.Before != nil || f.query.Limit != 0 {
		t.Errorf("query = %+v", f.query)
	}
	do(h, call{
		method: http.MethodPost, target: "/api/chats/10/messages", token: goodToken,
		body: `{"client_id":"3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11","text":"x","reply_to_id":7}`,
	})
	if f.send.ChatID != 10 || f.send.ReplyToID != 7 || f.send.ClientID.String() != "3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11" {
		t.Errorf("send = %+v", f.send)
	}
}

func TestAPI_ChatsRequireSession(t *testing.T) {
	h := newAPIHandler(t, &fakeAuth{}, APIDeps{Chats: &fakeChats{}})
	expectError(t, do(h, call{method: http.MethodGet, target: "/api/chats"}), http.StatusUnauthorized, "unauthorized")
}
