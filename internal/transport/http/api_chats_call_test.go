package http

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	domaincall "github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
)

// fakeCallSummaries — идущий звонок в чате 10.
type fakeCallSummaries struct{ asked [][]int64 }

func (f *fakeCallSummaries) ActiveCalls(_ context.Context, ids []int64) []domaincall.Summary {
	f.asked = append(f.asked, append([]int64(nil), ids...))
	for _, id := range ids {
		if id == 10 {
			return []domaincall.Summary{{
				CallID: domaincall.ID{1}, ChatID: 10, Kind: domaincall.KindGroup, StartedAt: apiNow,
				Participants: []domaincall.Participant{{PeerID: "QW5uYVNtaXJub3ZhMDE", UserID: 1, Name: "Анна"}},
			}}
		}
	}
	return nil
}

// Chat.call заполняется из идущих звонков: в списке и в одном чате.
func TestAPI_ChatCallSummary(t *testing.T) {
	calls := &fakeCallSummaries{}
	h := newAPIHandler(t, &fakeAuth{}, APIDeps{Chats: &fakeChats{}, Calls: calls})

	rec := do(h, call{method: http.MethodGet, target: "/api/chats", token: goodToken})
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	schematest.ValidateJSON(t, "openapi.yaml#/components/schemas/ChatList", rec.Body.Bytes())
	var list dto.ChatList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].Call == nil || list.Items[0].Call.Count != 1 || list.Items[0].Call.ChatId != 10 {
		t.Fatalf("list call = %+v", list.Items)
	}

	rec = do(h, call{method: http.MethodGet, target: "/api/chats/10", token: goodToken})
	schematest.ValidateJSON(t, "schemas/Chat.yaml", rec.Body.Bytes())
	var one dto.Chat
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if one.Call == nil || one.Call.Participants[0].Name != "Анна" {
		t.Fatalf("chat call = %+v", one.Call)
	}

	// Личный чат без звонка — null.
	rec = do(h, call{method: http.MethodPost, target: "/api/chats/direct", body: `{"user_id":2}`, token: goodToken})
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if one.Call != nil {
		t.Fatalf("direct chat call = %+v", one.Call)
	}
	if len(calls.asked) != 3 {
		t.Errorf("ActiveCalls asked %v", calls.asked)
	}
}
