package converter_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
)

var (
	t0   = time.Date(2026, 12, 11, 14, 32, 5, 0, time.UTC)
	anna = user.User{ID: 1, Login: "anna", Name: "Анна Смирнова", Email: "anna@example.org", PasswordHash: "$2a$12$secret"}
	oleg = user.User{ID: 2, Login: "oleg", Name: "Олег Ким"}

	clientID = chat.ClientID{0x3f, 0x0c, 0x1a, 0x52, 0x6a, 0x1e, 0x4c, 0x47, 0x9a, 0x3e, 0x5b, 0x1d, 0x1f, 0x0b, 0x9a, 0x11}
	callID   = call.ID{0x7b, 0x6f, 0x1e, 0x2a, 0x1c, 0x55, 0x4d, 0x0e, 0x8a, 0x7a, 0x0f, 0x2b, 0x8f, 0x6b, 0x2c, 0x10}
)

func textMessage() chat.Message {
	return chat.Message{
		ID: 501, ChatID: 10, AuthorID: 1, Kind: chat.KindText, Text: "Берите фонарики!",
		ReplyToID: 498, ReplyTo: &chat.Quote{MessageID: 498, AuthorID: 2, Text: "Во сколько встречаемся?"},
		Reactions: []chat.ReactionGroup{{Emoji: chat.EmojiThumbsUp, UserIDs: []int64{2, 1}}},
		ClientID:  clientID,
		CreatedAt: t0,
	}
}

func jsonMap(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return m
}

func TestUserAndMe(t *testing.T) {
	u := converter.User(anna)
	schematest.Validate(t, "schemas/User.yaml", u)
	if m := jsonMap(t, u); m["email"] != nil || len(m) != 3 {
		t.Errorf("User must expose only id, login, name: %v", m)
	}

	me := converter.Me(context.Background(), anna)
	schematest.Validate(t, "schemas/Me.yaml", me)
	if me.Email == nil || string(*me.Email) != anna.Email {
		t.Errorf("Me.Email = %v, want %q", me.Email, anna.Email)
	}
	if _, ok := jsonMap(t, me)["password_hash"]; ok {
		t.Error("password hash must never leave the domain")
	}

	noEmail := converter.Me(context.Background(), oleg)
	schematest.Validate(t, "schemas/Me.yaml", noEmail)
	if m := jsonMap(t, noEmail); m["email"] != nil {
		t.Errorf("empty email must be null, got %v", m["email"])
	}

	if got := converter.Users(nil); got == nil || len(got) != 0 {
		t.Errorf("Users(nil) = %#v, want empty slice", got)
	}
}

func TestInvite(t *testing.T) {
	active, err := converter.Invite(user.Invite{ID: 8, Code: "bmV3SW52aXRlQ29kZTAy", CreatedBy: 1, CreatedAt: t0}, nil)
	if err != nil || active.Status != dto.InviteStatusActive || active.UsedBy != nil || active.UsedAt != nil {
		t.Errorf("active invite = %+v, %v", active, err)
	}
	usedAt := t0.Add(time.Hour)
	used, err := converter.Invite(user.Invite{ID: 7, Code: "aW52aXRlQ29kZTAwMDAx", CreatedBy: 1, CreatedAt: t0, UsedBy: 2, UsedAt: &usedAt}, &oleg)
	if err != nil || used.Status != dto.InviteStatusUsed || used.UsedBy == nil || used.UsedBy.Id != 2 || used.UsedAt == nil {
		t.Errorf("used invite = %+v, %v", used, err)
	}
	schematest.Validate(t, "openapi.yaml#/components/schemas/InviteList", dto.InviteList{Items: []dto.Invite{active, used}})
}

// Отозванный инвайт не выдаётся за активный.
func TestInviteRevoked(t *testing.T) {
	revokedAt := t0.Add(time.Hour)
	got, err := converter.Invite(user.Invite{ID: 9, Code: "cmV2b2tlZEludml0ZTAx", CreatedBy: 1, CreatedAt: t0, RevokedAt: &revokedAt}, nil)
	if !errors.Is(err, converter.ErrInviteRevoked) {
		t.Fatalf("Invite(revoked) error = %v, want ErrInviteRevoked", err)
	}
	if got != (dto.Invite{}) {
		t.Errorf("Invite(revoked) = %+v, want zero value", got)
	}
}

func TestTextMessage(t *testing.T) {
	m, err := converter.Message(textMessage(), 1)
	if err != nil {
		t.Fatalf("Message: %v", err)
	}
	schematest.Validate(t, "schemas/Message.yaml", m)

	if m.Kind != dto.MessageKindText || m.Text == nil || *m.Text != "Берите фонарики!" || m.System != nil {
		t.Errorf("text message fields: %+v", m)
	}
	if m.ReplyTo == nil || m.ReplyTo.Id != 498 || m.ReplyTo.AuthorId != 2 {
		t.Errorf("reply_to = %+v", m.ReplyTo)
	}
	if m.ClientId == nil || m.ClientId.String() != "3f0c1a52-6a1e-4c47-9a3e-5b1d1f0b9a11" {
		t.Errorf("client_id = %v", m.ClientId)
	}
	if len(m.Reactions) != 1 || m.Reactions[0].Count != 2 || !m.Reactions[0].Mine || m.Reactions[0].Emoji != dto.EmojiThumbsUp {
		t.Errorf("reactions = %+v", m.Reactions)
	}

	// Тот же текст глазами другого пользователя: mine зависит от получателя.
	other, err := converter.Message(textMessage(), 3)
	if err != nil {
		t.Fatal(err)
	}
	if other.Reactions[0].Mine {
		t.Error("mine must be false for a user who did not react")
	}

	// Без ответа, реакций и client_id — null и [] вместо отсутствующих полей.
	plain := textMessage()
	plain.ReplyToID, plain.ReplyTo, plain.Reactions, plain.ClientID = 0, nil, nil, chat.ClientID{}
	pm, err := converter.Message(plain, 1)
	if err != nil {
		t.Fatal(err)
	}
	schematest.Validate(t, "schemas/Message.yaml", pm)
	j := jsonMap(t, pm)
	if j["reply_to"] != nil || j["client_id"] != nil || j["system"] != nil {
		t.Errorf("optional fields must be null: %v", j)
	}
	if r, ok := j["reactions"].([]any); !ok || len(r) != 0 {
		t.Errorf("reactions must be [], got %#v", j["reactions"])
	}
}

func TestSystemMessages(t *testing.T) {
	events := []chat.SystemEvent{
		{Type: chat.EventGroupCreated},
		{Type: chat.EventMembersAdded, UserIDs: []int64{3, 4}},
		{Type: chat.EventMemberRemoved, UserID: 4},
		{Type: chat.EventMemberLeft},
		{Type: chat.EventGroupRenamed, Title: "Настолки по пятницам"},
		{Type: chat.EventOwnerChanged, UserID: 3},
		{Type: chat.EventCallEnded, DurationSec: 720},
		{Type: chat.EventCallMissed, MissedReason: chat.MissedNoAnswer},
		{Type: chat.EventCallMissed, MissedReason: chat.MissedBusy},
	}
	for _, ev := range events {
		t.Run(string(ev.Type), func(t *testing.T) {
			msg := chat.Message{ID: 600, ChatID: 10, AuthorID: 1, Kind: chat.KindSystem, System: &ev, CreatedAt: t0}
			m, err := converter.Message(msg, 1)
			if err != nil {
				t.Fatalf("Message: %v", err)
			}
			schematest.Validate(t, "schemas/Message.yaml", m)
			j := jsonMap(t, m)
			sys, ok := j["system"].(map[string]any)
			if !ok || sys["event"] != string(ev.Type) {
				t.Errorf("system = %#v, want event %q", j["system"], ev.Type)
			}
			if j["text"] != nil || j["client_id"] != nil || j["reply_to"] != nil {
				t.Errorf("system message must have null text, client_id, reply_to: %v", j)
			}
		})
	}

	if _, err := converter.Message(chat.Message{ID: 1, Kind: chat.KindSystem}, 1); err == nil {
		t.Error("system message without event must fail")
	}
	if _, err := converter.SystemEvent(chat.SystemEvent{Type: "unknown"}); err == nil {
		t.Error("unknown system event must fail")
	}
	if _, err := converter.SystemEvent(chat.SystemEvent{Type: chat.EventMembersAdded}); err == nil {
		t.Error("members_added without users must fail")
	}
	// Неверная причина пропущенного звонка не проходит схему.
	bad, err := converter.Message(chat.Message{
		ID: 1, ChatID: 1, AuthorID: 1, Kind: chat.KindSystem, CreatedAt: t0,
		System: &chat.SystemEvent{Type: chat.EventCallMissed, MissedReason: "lost"},
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(bad)
	if schematest.Check(t, "schemas/Message.yaml", raw) == nil {
		t.Error("schema must reject unknown call_missed reason")
	}
}

func TestChat(t *testing.T) {
	last := textMessage()
	group := chat.View{
		Chat:                    chat.Chat{ID: 10, Type: chat.TypeGroup, Title: "Поход на выходных", OwnerID: 1, LastMessageID: 501, CreatedAt: t0},
		MemberCount:             4,
		LastMessage:             &last,
		UnreadCount:             3,
		MyLastReadMessageID:     498,
		OthersLastReadMessageID: 501,
	}
	summary := call.Summary{
		CallID: callID, ChatID: 10, Kind: call.KindGroup, StartedAt: t0,
		Participants: []call.Participant{{PeerID: "Qm9sZWdLaW0xMjM0", UserID: 2, Name: "Олег Ким"}},
	}
	c, err := converter.Chat(group, &summary, 1)
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	schematest.Validate(t, "schemas/Chat.yaml", c)
	if c.Type != dto.ChatTypeGroup || c.Title == nil || *c.Title != "Поход на выходных" || c.Peer != nil {
		t.Errorf("group chat = %+v", c)
	}
	if c.Call == nil || c.Call.Count != 1 || c.Call.Capacity != 5 {
		t.Errorf("call summary = %+v", c.Call)
	}

	direct := chat.View{
		Chat:        chat.Chat{ID: 11, Type: chat.TypeDirect, OwnerID: 1, DirectUserLo: 1, DirectUserHi: 2, CreatedAt: t0},
		Peer:        &oleg,
		MemberCount: 2,
	}
	d, err := converter.Chat(direct, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	schematest.Validate(t, "schemas/Chat.yaml", d)
	j := jsonMap(t, d)
	if j["title"] != nil || j["last_message"] != nil || j["call"] != nil {
		t.Errorf("direct chat optional fields must be null: %v", j)
	}
	if d.Peer == nil || d.Peer.Id != 2 {
		t.Errorf("peer = %+v", d.Peer)
	}
}

func TestMembers(t *testing.T) {
	ms := converter.Members([]chat.MemberProfile{
		{User: anna, IsOwner: true, JoinedAt: t0},
		{User: oleg, JoinedAt: t0},
	})
	for _, m := range ms {
		schematest.Validate(t, "schemas/Member.yaml", m)
	}
	if !ms[0].IsOwner || ms[1].IsOwner {
		t.Errorf("owner flags = %v, %v", ms[0].IsOwner, ms[1].IsOwner)
	}
}

func TestMessageReactions(t *testing.T) {
	r := converter.MessageReactions(10, 501, []chat.ReactionGroup{
		{Emoji: chat.EmojiFire, UserIDs: []int64{1}},
		{Emoji: chat.EmojiHeart, UserIDs: []int64{2, 3}},
		{Emoji: chat.EmojiCry}, // пустая группа пропускается
	}, 3)
	schematest.Validate(t, "schemas/MessageReactions.yaml", r)
	if len(r.Reactions) != 2 || r.Reactions[0].Mine || !r.Reactions[1].Mine {
		t.Errorf("reactions = %+v", r.Reactions)
	}
	empty := converter.MessageReactions(10, 501, nil, 3)
	schematest.Validate(t, "schemas/MessageReactions.yaml", empty)
}

func TestCallModels(t *testing.T) {
	userPeer := call.Peer{ID: "QW5uYVNtaXJub3ZhMDE", UserID: 1, Name: "Анна Смирнова", MicAvailable: true, JoinedAt: t0}
	guestPeer := call.Peer{ID: "S2F0eWFHdWVzdDAwMDE", IsGuest: true, Name: "Катя", MicAvailable: true, JoinedAt: t0}

	for _, p := range converter.CallPeers([]call.Peer{userPeer, guestPeer}) {
		schematest.Validate(t, "schemas/CallPeer.yaml", p)
	}
	if g := converter.CallPeer(guestPeer); g.UserId != nil || !g.IsGuest {
		t.Errorf("guest peer = %+v", g)
	}
	if u := converter.CallPeer(userPeer); u.UserId == nil || *u.UserId != 1 {
		t.Errorf("user peer = %+v", u)
	}

	room := &call.Room{ID: callID, ChatID: 10, Kind: call.KindGroup, State: call.StateActive, StartedAt: t0, Peers: []call.Peer{userPeer, guestPeer}}
	s := converter.CallSummary(room.Summary())
	schematest.Validate(t, "schemas/CallSummary.yaml", s)
	if s.Count != 2 || s.Kind != dto.CallKindGroup || s.CallId.String() != "7b6f1e2a-1c55-4d0e-8a7a-0f2b8f6b2c10" {
		t.Errorf("summary = %+v", s)
	}
	if converter.CallKind(call.KindDirect) != dto.CallKindDirect {
		t.Error("CallKind(direct)")
	}

	link := converter.GuestLink(call.GuestLink{Token: "Z3Vlc3RMaW5rVG9rZW4x", CallID: callID}, "https://stream.local/")
	schematest.Validate(t, "schemas/GuestLink.yaml", link)
	if link.Url != "https://stream.local/g/Z3Vlc3RMaW5rVG9rZW4x" {
		t.Errorf("guest link url = %q", link.Url)
	}
}

func TestErrors(t *testing.T) {
	cases := map[error]dto.FieldErrorCode{
		field.ErrRequired:      dto.FieldErrorCodeRequired,
		field.ErrTooShort:      dto.FieldErrorCodeTooShort,
		field.ErrTooLong:       dto.FieldErrorCodeTooLong,
		field.ErrInvalidFormat: dto.FieldErrorCodeInvalidFormat,
		field.ErrInvalid:       dto.FieldErrorCodeInvalid,
		field.ErrNotFound:      dto.FieldErrorCodeNotFound,
		field.ErrNotMember:     dto.FieldErrorCodeNotMember,
		field.ErrSelf:          dto.FieldErrorCodeSelf,
	}
	for err, want := range cases {
		if got, ok := converter.FieldErrorCode(err); !ok || got != want {
			t.Errorf("FieldErrorCode(%v) = %q, %v; want %q", err, got, ok, want)
		}
	}
	if _, ok := converter.FieldErrorCode(errors.New("boom")); ok {
		t.Error("unrelated error must not map to a field code")
	}

	e := converter.Error(dto.ErrorCodeValidationFailed, "Проверьте поля.", map[string]dto.FieldErrorCode{"login": dto.FieldErrorCodeTaken})
	schematest.Validate(t, "openapi.yaml#/components/schemas/Error", e)
	if e.Error.Fields == nil || (*e.Error.Fields)["login"] != dto.FieldErrorCodeTaken {
		t.Errorf("error fields = %+v", e.Error.Fields)
	}
	plain := converter.Error(dto.ErrorCodeNotFound, "Не найдено.", nil)
	schematest.Validate(t, "openapi.yaml#/components/schemas/Error", plain)
	if _, ok := jsonMap(t, plain)["error"].(map[string]any)["fields"]; ok {
		t.Error("empty fields must be omitted")
	}
}
