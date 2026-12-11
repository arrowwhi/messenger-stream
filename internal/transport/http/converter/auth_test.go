package converter_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/schematest"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

func TestUserError(t *testing.T) {
	tests := []struct {
		err    error
		status int
		code   dto.ErrorCode
	}{
		{user.ErrUnauthorized, http.StatusUnauthorized, dto.ErrorCodeUnauthorized},
		{user.ErrInvalidCredentials, http.StatusUnauthorized, dto.ErrorCodeInvalidCredentials},
		{user.ErrInviteInvalid, http.StatusNotFound, dto.ErrorCodeInviteInvalid},
		{user.ErrNotFound, http.StatusNotFound, dto.ErrorCodeNotFound},
		{user.ErrLoginTaken, http.StatusConflict, dto.ErrorCodeLoginTaken},
		{user.ErrInviteUsed, http.StatusConflict, dto.ErrorCodeInviteUsed},
		{user.ErrInviteLimit, http.StatusConflict, dto.ErrorCodeInviteLimit},
		{auth.ErrInvalidCursor, http.StatusBadRequest, dto.ErrorCodeBadRequest},
		{fmt.Errorf("wrapped: %w", user.ErrInviteUsed), http.StatusConflict, dto.ErrorCodeInviteUsed},
		{
			user.Fields(map[string]error{"name": field.ErrTooLong, "x": errors.New("odd")}),
			http.StatusUnprocessableEntity, dto.ErrorCodeValidationFailed,
		},
	}
	for _, tt := range tests {
		status, body, ok := converter.UserError(tt.err)
		if !ok || status != tt.status || body.Error.Code != tt.code {
			t.Errorf("UserError(%v) = %d %q %v, want %d %q", tt.err, status, body.Error.Code, ok, tt.status, tt.code)
		}
		if body.Error.Message == "" {
			t.Errorf("UserError(%v): empty message", tt.err)
		}
		schematest.Validate(t, "openapi.yaml#/components/schemas/Error", body)
	}

	_, body, _ := converter.UserError(user.ErrLoginTaken)
	if body.Error.Fields == nil || (*body.Error.Fields)["login"] != dto.FieldErrorCodeTaken {
		t.Errorf("login_taken fields = %v", body.Error.Fields)
	}
	_, body, _ = converter.UserError(user.Fields(map[string]error{"name": field.ErrTooLong, "x": errors.New("odd")}))
	if f := *body.Error.Fields; f["name"] != dto.FieldErrorCodeTooLong || f["x"] != dto.FieldErrorCodeInvalid {
		t.Errorf("validation fields = %v", f)
	}

	if _, _, ok := converter.UserError(errors.New("boom")); ok {
		t.Error("unknown error must not be mapped")
	}
}

func TestInviteAndUserLists(t *testing.T) {
	used := t0
	list, err := converter.InviteList([]user.InviteWithUser{
		{Invite: user.Invite{ID: 8, Code: "bmV3SW52aXRlQ29kZTAy", CreatedAt: t0}},
		{Invite: user.Invite{ID: 7, Code: "aW52aXRlQ29kZTAwMDAx", CreatedAt: t0, UsedBy: 2, UsedAt: &used}, UsedBy: &oleg},
		// Пользователь удалён вручную: инвайт использован, профиля нет.
		{Invite: user.Invite{ID: 6, Code: "aW52aXRlQ29kZTAwMDA2", CreatedAt: t0, UsedAt: &used}},
	}, "next")
	if err != nil {
		t.Fatal(err)
	}
	schematest.Validate(t, "openapi.yaml#/components/schemas/InviteList", list)
	if list.NextCursor == nil || *list.NextCursor != "next" || list.Items[1].UsedBy == nil {
		t.Errorf("InviteList = %+v", list)
	}

	empty, err := converter.InviteList(nil, "")
	if err != nil || empty.Items == nil || empty.NextCursor != nil {
		t.Errorf("empty InviteList = %+v, %v", empty, err)
	}
	if _, err := converter.InviteList([]user.InviteWithUser{{Invite: user.Invite{RevokedAt: &used}}}, ""); err == nil {
		t.Error("revoked invite must not be listed")
	}

	users := converter.UserList([]user.User{anna, oleg}, "")
	schematest.Validate(t, "openapi.yaml#/components/schemas/UserList", users)
	if users.NextCursor != nil || len(users.Items) != 2 {
		t.Errorf("UserList = %+v", users)
	}
}

// Всё, что пропускает user.ValidateEmail, обязано сериализоваться в ответе:
// иначе сохранённый email ломает /api/me и вход (500).
func TestMe_ValidEmailsSerialize(t *testing.T) {
	emails := []string{
		"anna@example.org", "ANNA@Example.ORG", "anna.smirnova+tag@mail.example.org",
		"a_b-c@sub.example.co.uk", "o'brien@example.org", "x@y.zz", "anna@-example.org",
		"user@example.org.", "a..b@example.org", "a,b@example.org", "<a@b.org>", `"a"@b.org`,
		"a@b.org ", "Anna <a@b.org>", "a@[127.0.0.1]", "a@b.c.d.e.f", "я@пример.рф",
	}
	for _, e := range emails {
		if user.ValidateEmail(e) != nil {
			continue
		}
		u := anna
		u.Email = e
		body, err := json.Marshal(converter.Me(context.Background(), u))
		if err != nil {
			t.Errorf("Me with valid email %q: marshal: %v", e, err)
			continue
		}
		if !strings.Contains(string(body), `"email":`) || strings.Contains(string(body), `"email":null`) {
			t.Errorf("Me with valid email %q lost it: %s", e, body)
		}
	}
}

// Email, лежащий в базе с прежних времён и не проходящий проверку, отдаётся
// как null, а не роняет ответ.
func TestMe_StoredInvalidEmailIsNull(t *testing.T) {
	for _, e := range []string{"user@example.org.", "a..b@example.org", "a,b@example.org"} {
		u := anna
		u.Email = e
		me := converter.Me(context.Background(), u)
		if _, err := json.Marshal(me); err != nil {
			t.Fatalf("Me with stored %q: marshal: %v", e, err)
		}
		if me.Email != nil {
			t.Errorf("Me with stored %q: email = %v, want null", e, *me.Email)
		}
		schematest.Validate(t, "schemas/Me.yaml", me)
	}
}
