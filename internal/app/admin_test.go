package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
)

func TestParseAdminArgs(t *testing.T) {
	ok := []struct {
		args []string
		want adminCommand
	}{
		{[]string{"create-user", "-login", "anna", "-name", "Анна"}, adminCommand{name: "create-user", login: "anna", uname: "Анна"}},
		{
			[]string{"create-user", "-login", "anna", "-name", "Анна", "-email", "a@b.org"},
			adminCommand{name: "create-user", login: "anna", uname: "Анна", email: "a@b.org"},
		},
		{[]string{"reset-password", "-login", "anna"}, adminCommand{name: "reset-password", login: "anna"}},
	}
	for _, tt := range ok {
		got, err := parseAdminArgs(tt.args, io.Discard)
		if err != nil || got != tt.want {
			t.Errorf("parseAdminArgs(%q) = %+v, %v; want %+v", tt.args, got, err, tt.want)
		}
	}

	bad := [][]string{
		nil,
		{"drop-database"},
		{"create-user", "-login", "anna"}, // нет имени
		{"reset-password"},                // нет логина
		{"reset-password", "-login", "anna", "-password", "x"},   // пароль флагом не принимается
		{"reset-password", "-login", "anna", "secret-password1"}, // и аргументом тоже
	}
	for _, args := range bad {
		if _, err := parseAdminArgs(args, io.Discard); !errors.Is(err, errUsage) {
			t.Errorf("parseAdminArgs(%q) = %v, want errUsage", args, err)
		}
	}
}

func pipeIO(stdin string) adminIO {
	return adminIO{
		stdin:      strings.NewReader(stdin),
		stdout:     io.Discard,
		stderr:     io.Discard,
		isTerminal: func() bool { return false },
		readHidden: func() (string, error) { return "", errors.New("not a terminal") },
	}
}

func TestReadPassword_FromPipe(t *testing.T) {
	for in, want := range map[string]string{
		"secret-password\n":         "secret-password",
		"secret-password\r\nrest\n": "secret-password",
		"no-newline":                "no-newline",
		"\tspaces kept \n":          "\tspaces kept ",
	} {
		got, err := readPassword(pipeIO(in))
		if err != nil || got != want {
			t.Errorf("readPassword(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := readPassword(pipeIO("\n")); err == nil {
		t.Error("empty password must fail")
	}
}

func TestReadPassword_FromTerminal(t *testing.T) {
	var prompts bytes.Buffer
	answers := []string{"secret-password", "secret-password"}
	aio := adminIO{
		stderr:     &prompts,
		isTerminal: func() bool { return true },
		readHidden: func() (string, error) {
			v := answers[0]
			answers = answers[1:]
			return v, nil
		},
	}
	got, err := readPassword(aio)
	if err != nil || got != "secret-password" {
		t.Fatalf("readPassword = %q, %v", got, err)
	}
	if strings.Contains(prompts.String(), "secret-password") {
		t.Error("password echoed to stderr")
	}

	answers = []string{"one-password", "other-password"}
	if _, err := readPassword(aio); err == nil {
		t.Error("mismatched passwords must fail")
	}
}

func TestRunAdmin_UsageErrorDoesNotTouchDatabase(t *testing.T) {
	var stderr bytes.Buffer
	aio := pipeIO("secret-password\n")
	aio.stderr = &stderr
	err := runAdmin(context.Background(), "", []string{"create-user"}, aio)
	if !errors.Is(err, errUsage) || !strings.Contains(stderr.String(), "admin create-user") {
		t.Errorf("runAdmin = %v, stderr %q", err, stderr.String())
	}
}

func TestDescribeAdminError(t *testing.T) {
	err := describeAdminError(&user.ValidationError{Fields: map[string]error{
		"password": field.ErrTooShort, "login": field.ErrInvalidFormat,
	}})
	if !strings.Contains(err.Error(), "login: invalid format, password: too short") {
		t.Errorf("describe validation = %v", err)
	}
	if err := describeAdminError(user.ErrLoginTaken); !strings.Contains(err.Error(), "taken") {
		t.Errorf("describe taken = %v", err)
	}
	if err := describeAdminError(user.ErrNotFound); !strings.Contains(err.Error(), "not found") {
		t.Errorf("describe not found = %v", err)
	}
	other := errors.New("boom")
	if err := describeAdminError(other); !errors.Is(err, other) {
		t.Errorf("describe other = %v", err)
	}
}
