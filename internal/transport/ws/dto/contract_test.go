package dto_test

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	httpconv "github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/ws/dto"
)

// sample — образец кадра: definition в api/ws/protocol.yaml, тип и нагрузка.
type sample struct {
	def     string
	typ     dto.Type
	id      string
	payload any
}

var (
	t0     = time.Date(2026, 12, 11, 15, 0, 0, 0, time.UTC)
	anna   = user.User{ID: 1, Login: "anna", Name: "Анна Смирнова"}
	callID = call.ID{0x7b, 0x6f, 0x1e, 0x2a, 0x1c, 0x55, 0x4d, 0x0e, 0x8a, 0x7a, 0x0f, 0x2b, 0x8f, 0x6b, 0x2c, 0x10}
	uid    = dto.UUID(callID)
)

func fixtureRoom() *call.Room {
	r := &call.Room{
		ID: callID, ChatID: 10, Kind: call.KindGroup, State: call.StateActive,
		Title: "Поход на выходных", StartedAt: t0, ActiveSince: t0,
		Peers: []call.Peer{
			{ID: "QW5uYVNtaXJub3ZhMDE", UserID: 1, Name: "Анна Смирнова", MicAvailable: true, JoinedAt: t0},
			{ID: "S2F0eWFHdWVzdDAwMDE", IsGuest: true, Name: "Катя", MicAvailable: true, JoinedAt: t0.Add(time.Minute)},
		},
		ScreenPeerID: "QW5uYVNtaXJub3ZhMDE",
		GuestLink:    &call.GuestLink{Token: "Z3Vlc3RMaW5rVG9rZW4x", CallID: callID, CreatedBy: 1, CreatedAt: t0},
	}
	r.Chat.Append(call.ChatMessage{PeerID: "S2F0eWFHdWVzdDAwMDE", Name: "Катя", IsGuest: true, Kind: call.ChatSystem, Event: call.ChatJoined, SentAt: t0})
	r.Chat.Append(call.ChatMessage{PeerID: "S2F0eWFHdWVzdDAwMDE", Name: "Катя", IsGuest: true, Kind: call.ChatText, Text: "Меня слышно?", SentAt: t0})
	return r
}

func samples(t *testing.T) []sample {
	t.Helper()
	room := fixtureRoom()
	direct := &call.Room{ID: callID, ChatID: 11, Kind: call.KindDirect, State: call.StateRinging, StartedAt: t0}

	msg, err := httpconv.Message(chat.Message{
		ID: 501, ChatID: 10, AuthorID: 1, Kind: chat.KindText, Text: "Берите фонарики!",
		Reactions: []chat.ReactionGroup{{Emoji: chat.EmojiFire, UserIDs: []int64{2}}}, CreatedAt: t0,
	}, 2)
	if err != nil {
		t.Fatal(err)
	}
	missed, err := httpconv.Message(chat.Message{
		ID: 502, ChatID: 11, AuthorID: 1, Kind: chat.KindSystem, CreatedAt: t0,
		System: &chat.SystemEvent{Type: chat.EventCallMissed, MissedReason: chat.MissedNoAnswer},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}
	summary := room.Summary()
	chatDTO, err := httpconv.Chat(chat.View{
		Chat:        chat.Chat{ID: 10, Type: chat.TypeGroup, Title: "Поход на выходных", OwnerID: 1, LastMessageID: 501, CreatedAt: t0},
		MemberCount: 3, LastMessage: &chat.Message{ID: 501, ChatID: 10, AuthorID: 1, Kind: chat.KindText, Text: "Берите фонарики!", CreatedAt: t0},
		UnreadCount: 1, MyLastReadMessageID: 500, OthersLastReadMessageID: 501,
	}, &summary, 2)
	if err != nil {
		t.Fatal(err)
	}
	link := httpconv.GuestLink(*room.GuestLink, "https://stream.local")
	ring := converter.CallRing(direct, anna)
	chatID := int64(10)

	return []sample{
		// сервер → клиент
		{def: "ServerReady", typ: dto.TypeReady, payload: converter.ReadyForUser(1, t0, []call.Summary{summary}, []dto.CallRingPayload{ring})},
		{def: "ServerReady", typ: dto.TypeReady, payload: converter.ReadyForUser(1, t0, nil, nil)},
		{def: "ServerReady", typ: dto.TypeReady, payload: converter.ReadyForGuest(room.Peers[1], t0, summary)},
		{def: "ServerMessageNew", typ: dto.TypeMessageNew, payload: dto.MessageNewPayload{Message: msg}},
		{def: "ServerMessageNew", typ: dto.TypeMessageNew, payload: dto.MessageNewPayload{Message: missed}},
		{def: "ServerMessageReaction", typ: dto.TypeMessageReaction, payload: httpconv.MessageReactions(10, 501, []chat.ReactionGroup{{Emoji: chat.EmojiHeart, UserIDs: []int64{1, 2}}}, 2)},
		{def: "ServerChatRead", typ: dto.TypeChatRead, payload: dto.ChatReadPayload{ChatID: 10, UserID: 2, LastReadMessageID: 501}},
		{def: "ServerChatTyping", typ: dto.TypeChatTyping, payload: dto.ChatTypingPayload{ChatID: 10, UserID: 2}},
		{def: "ServerPresenceSnapshot", typ: dto.TypePresenceSnapshot, payload: dto.PresenceSnapshotPayload{Users: []dto.PresenceUser{
			{UserID: 2, Online: true},
			{UserID: 3, LastSeenAt: &t0},
			{UserID: 4},
		}}},
		{def: "ServerPresenceSnapshot", typ: dto.TypePresenceSnapshot, payload: dto.PresenceSnapshotPayload{Users: []dto.PresenceUser{}}},
		{def: "ServerPresenceChanged", typ: dto.TypePresenceChanged, payload: dto.PresenceUser{UserID: 2, Online: true}},
		{def: "ServerPresenceChanged", typ: dto.TypePresenceChanged, payload: dto.PresenceUser{UserID: 2, LastSeenAt: &t0}},
		{def: "ServerChatCreated", typ: dto.TypeChatCreated, payload: dto.ChatPayload{Chat: chatDTO}},
		{def: "ServerChatUpdated", typ: dto.TypeChatUpdated, payload: dto.ChatPayload{Chat: chatDTO}},
		{def: "ServerChatRemoved", typ: dto.TypeChatRemoved, payload: dto.ChatRemovedPayload{ChatID: 10}},
		{def: "ServerCallSummary", typ: dto.TypeCallSummary, payload: converter.CallSummary(10, &summary)},
		{def: "ServerCallSummary", typ: dto.TypeCallSummary, payload: converter.CallSummary(10, nil)},
		{def: "ServerCallRing", typ: dto.TypeCallRing, payload: ring},
		{def: "ServerCallState", typ: dto.TypeCallState, payload: converter.CallState(room, "QW5uYVNtaXJub3ZhMDE", false, "https://stream.local")},
		{def: "ServerCallState", typ: dto.TypeCallState, payload: converter.CallState(room, "S2F0eWFHdWVzdDAwMDE", true, "https://stream.local")},
		{def: "ServerCallState", typ: dto.TypeCallState, payload: converter.CallState(direct, "QW5uYVNtaXJub3ZhMDE", false, "https://stream.local")},
		{def: "ServerCallPeerJoined", typ: dto.TypeCallPeerJoined, payload: dto.CallPeerPayload{CallID: uid, Peer: httpconv.CallPeer(room.Peers[1])}},
		{def: "ServerCallPeerUpdated", typ: dto.TypeCallPeerUpdated, payload: dto.CallPeerPayload{CallID: uid, Peer: httpconv.CallPeer(room.Peers[0])}},
		{def: "ServerCallPeerLeft", typ: dto.TypeCallPeerLeft, payload: converter.CallPeerLeft(callID, "S2F0eWFHdWVzdDAwMDE", call.LeftLost)},
		{def: "ServerCallScreen", typ: dto.TypeCallScreen, payload: converter.CallScreen(callID, "QW5uYVNtaXJub3ZhMDE")},
		{def: "ServerCallScreen", typ: dto.TypeCallScreen, payload: converter.CallScreen(callID, "")},
		{def: "ServerCallSignal", typ: dto.TypeCallSignal, payload: dto.CallSignalPayload{
			CallID: uid, FromPeerID: "S2F0eWFHdWVzdDAwMDE", Kind: dto.SignalDescription,
			Data: json.RawMessage(`{"type":"offer","sdp":"v=0\r\n"}`),
		}},
		{def: "ServerCallSignal", typ: dto.TypeCallSignal, payload: dto.CallSignalPayload{
			CallID: uid, FromPeerID: "S2F0eWFHdWVzdDAwMDE", Kind: dto.SignalCandidate,
		}},
		{def: "ServerCallChat", typ: dto.TypeCallChat, payload: dto.CallChatPayload{CallID: uid, Message: converter.CallChatMessage(room.Chat.Items()[1])}},
		{def: "ServerCallGuestLink", typ: dto.TypeCallGuestLink, payload: dto.CallGuestLinkPayload{CallID: uid, Link: &link}},
		{def: "ServerCallGuestLink", typ: dto.TypeCallGuestLink, payload: dto.CallGuestLinkPayload{CallID: uid}},
		{def: "ServerCallEnded", typ: dto.TypeCallEnded, payload: converter.CallEnded(room, call.EndEnded, t0.Add(34*time.Minute))},
		{def: "ServerCallEnded", typ: dto.TypeCallEnded, payload: converter.CallEnded(direct, call.EndAnsweredElsewhere, t0)},
		{def: "ServerAck", typ: dto.TypeAck, payload: dto.AckPayload{ID: "c-17", CallID: &uid}},
		{def: "ServerAck", typ: dto.TypeAck, payload: dto.AckPayload{ID: "c-18"}},
		{def: "ServerError", typ: dto.TypeError, payload: dto.ErrorPayload{ID: "c-19", Code: converter.ErrorCode(call.ErrRoomFull), Message: "В звонке уже 5 человек — это максимум."}},
		{def: "ServerError", typ: dto.TypeError, payload: dto.ErrorPayload{Code: dto.ErrBadRequest, Message: "Некорректный кадр."}},
		{def: "ServerPong", typ: dto.TypePong, payload: dto.EmptyPayload{}},

		// клиент → сервер
		{def: "ClientPing", typ: dto.TypePing, payload: dto.EmptyPayload{}},
		{def: "ClientTyping", typ: dto.TypeTyping, payload: dto.ChatIDPayload{ChatID: 10}},
		{def: "ClientCallInvite", typ: dto.TypeCallInvite, id: "c-17", payload: dto.ChatIDPayload{ChatID: 11}},
		{def: "ClientCallAccept", typ: dto.TypeCallAccept, id: "c-20", payload: dto.CallIDPayload{CallID: uid}},
		{def: "ClientCallDecline", typ: dto.TypeCallDecline, payload: dto.CallIDPayload{CallID: uid}},
		{def: "ClientCallCancel", typ: dto.TypeCallCancel, payload: dto.CallIDPayload{CallID: uid}},
		{def: "ClientCallJoin", typ: dto.TypeCallJoin, id: "c-18", payload: dto.CallJoinPayload{ChatID: &chatID}},
		{def: "ClientCallJoin", typ: dto.TypeCallJoin, id: "g-1", payload: dto.CallJoinPayload{}},
		{def: "ClientCallLeave", typ: dto.TypeCallLeave, payload: dto.CallIDPayload{CallID: uid}},
		{def: "ClientCallSignal", typ: dto.TypeCallSignalSend, payload: dto.CallSignalCommandPayload{
			CallID: uid, ToPeerID: "QW5uYVNtaXJub3ZhMDE", Kind: dto.SignalCandidate,
			Data: json.RawMessage(`{"candidate":"candidate:1 1 udp 2122260223 192.0.2.10 54321 typ host","sdpMid":"0","sdpMLineIndex":0}`),
		}},
		{def: "ClientCallMedia", typ: dto.TypeCallMedia, payload: dto.CallMediaPayload{CallID: uid, Muted: true, MicAvailable: true}},
		{def: "ClientCallScreenStart", typ: dto.TypeCallScreenStart, id: "c-30", payload: dto.CallIDPayload{CallID: uid}},
		{def: "ClientCallScreenStop", typ: dto.TypeCallScreenStop, payload: dto.CallIDPayload{CallID: uid}},
		{def: "ClientCallChatSend", typ: dto.TypeCallChatSend, id: "g-2", payload: dto.CallChatSendPayload{
			CallID: uid, ClientID: dto.UUID{0x9a, 0x1d, 0x2c, 0x3b, 0x4e, 0x5f, 0x4a, 0x6b, 0x8c, 0x7d, 0x0e, 0x1f, 0x2a, 0x3b, 0x4c, 0x5d}, Text: "Меня слышно?",
		}},
		{def: "ClientGuestAuth", typ: dto.TypeGuestAuth, payload: dto.GuestAuthPayload{GuestToken: "Z3Vlc3RTZXNzaW9uVG9rZW4wMDAwMDAwMQ"}},
	}
}

// encode собирает кадр: сервер — через dto.Encode, клиент — конверт с id.
func encode(t *testing.T, s sample) []byte {
	t.Helper()
	if strings.HasPrefix(s.def, "Server") {
		raw, err := dto.Encode(s.typ, s.payload)
		if err != nil {
			t.Fatalf("%s: %v", s.def, err)
		}
		return raw
	}
	payload, err := json.Marshal(s.payload)
	if err != nil {
		t.Fatalf("%s: %v", s.def, err)
	}
	raw, err := json.Marshal(dto.Envelope{Type: s.typ, ID: s.id, Payload: payload})
	if err != nil {
		t.Fatalf("%s: %v", s.def, err)
	}
	return raw
}

// Каждый образец сериализуется и проходит свою схему и общую схему направления.
func TestFramesMatchSchema(t *testing.T) {
	for i, s := range samples(t) {
		raw := encode(t, s)
		schematest.ValidateJSON(t, "ws/protocol.yaml#/definitions/"+s.def, raw)
		union := "ws/protocol.yaml#/definitions/ClientMessage"
		if strings.HasPrefix(s.def, "Server") {
			union = "ws/protocol.yaml#/definitions/ServerMessage"
		}
		schematest.ValidateJSON(t, union, raw)

		env, err := dto.Decode(raw)
		if err != nil || env.Type != s.typ || env.ID != s.id {
			t.Errorf("sample %d (%s): Decode = %+v, %v", i, s.def, env, err)
		}
	}
}

// Образцы покрывают все кадры схемы, а константы типов совпадают со схемой.
func TestFramesCoverSchema(t *testing.T) {
	doc, ok := schematest.LoadYAML(t, "ws/protocol.yaml").(map[string]any)
	if !ok {
		t.Fatal("protocol.yaml is not an object")
	}
	defs, ok := doc["definitions"].(map[string]any)
	if !ok {
		t.Fatal("protocol.yaml has no definitions")
	}

	covered := map[string]dto.Type{}
	for _, s := range samples(t) {
		covered[s.def] = s.typ
	}

	var server, client []dto.Type
	for name, def := range defs {
		isServer := strings.HasPrefix(name, "Server") && name != "ServerMessage"
		isClient := strings.HasPrefix(name, "Client") && name != "ClientMessage"
		if !isServer && !isClient {
			continue
		}
		typ, ok := covered[name]
		if !ok {
			t.Errorf("no sample for definition %s", name)
			continue
		}
		// Константа type в схеме совпадает с константой Go.
		props, _ := def.(map[string]any)["properties"].(map[string]any)
		schemaType, _ := props["type"].(map[string]any)["const"].(string)
		if schemaType != string(typ) {
			t.Errorf("%s: schema type %q, Go constant %q", name, schemaType, typ)
		}
		if isServer {
			server = append(server, typ)
		} else {
			client = append(client, typ)
		}
	}

	assertSameTypes(t, "server", server, dto.ServerTypes)
	assertSameTypes(t, "client", client, dto.ClientTypes)
}

func assertSameTypes(t *testing.T, side string, fromSchema, fromGo []dto.Type) {
	t.Helper()
	a := slices.Clone(fromSchema)
	b := slices.Clone(fromGo)
	sort.Slice(a, func(i, j int) bool { return a[i] < a[j] })
	sort.Slice(b, func(i, j int) bool { return b[i] < b[j] })
	if !slices.Equal(a, b) {
		t.Errorf("%s frame types differ:\nschema: %v\ngo:     %v", side, a, b)
	}
}

// Примеры из api/asyncapi.yaml проходят схемы своих сообщений: AsyncAPI CLI
// примеры с payload в формате JSON Schema draft-07 не проверяет.
func TestAsyncAPIExamplesMatchSchema(t *testing.T) {
	doc, _ := schematest.LoadYAML(t, "asyncapi.yaml").(map[string]any)
	components, _ := doc["components"].(map[string]any)
	messages, _ := components["messages"].(map[string]any)
	if len(messages) == 0 {
		t.Fatal("asyncapi.yaml has no component messages")
	}
	for key, m := range messages {
		msg, _ := m.(map[string]any)
		payload, _ := msg["payload"].(map[string]any)
		schema, _ := payload["schema"].(map[string]any)
		ref, _ := schema["$ref"].(string)
		ref = strings.TrimPrefix(ref, "./")
		if ref == "" {
			t.Errorf("message %s: no payload schema $ref", key)
			continue
		}
		examples, _ := msg["examples"].([]any)
		if len(examples) == 0 {
			t.Errorf("message %s: no examples", key)
		}
		for i, e := range examples {
			ex, _ := e.(map[string]any)
			raw, err := json.Marshal(ex["payload"])
			if err != nil {
				t.Fatal(err)
			}
			schematest.ValidateJSON(t, ref, raw)
			var frame struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(raw, &frame); err != nil || frame.Type != msg["name"] {
				t.Errorf("message %s example %d: type %q, message name %v", key, i, frame.Type, msg["name"])
			}
		}
	}
}

// Схема отвергает кадры, которых нет в протоколе, и лишние поля.
func TestSchemaRejectsUnknownFrames(t *testing.T) {
	bad := []string{
		`{"type":"message.edit","payload":{}}`,
		`{"type":"ping","payload":{},"extra":1}`,
		`{"type":"typing","payload":{"chat_id":10,"user_id":1}}`,
	}
	for _, raw := range bad {
		if schematest.Check(t, "ws/protocol.yaml#/definitions/ClientMessage", []byte(raw)) == nil {
			t.Errorf("ClientMessage accepted %s", raw)
		}
	}
	if _, err := dto.Decode([]byte(`{"payload":{}}`)); err == nil {
		t.Error("Decode must reject a frame without type")
	}
}
