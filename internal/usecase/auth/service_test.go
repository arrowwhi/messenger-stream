package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/arrowwhi/messenger-stream/internal/domain/field"
	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth/mocks"
)

const (
	dummyHash  = "$dummy-hash"
	annaHash   = "$anna-hash"
	inviteCode = "aW52aXRlQ29kZTAwMDAx"
	token      = "session-token"
)

var (
	now     = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	errDB   = errors.New("db is down")
	anna    = user.User{ID: 1, Login: "anna", Name: "Анна", PasswordHash: annaHash, CreatedAt: now}
	ctxTest = context.Background()
)

type env struct {
	svc      *auth.Service
	users    *mocks.MockUserRepository
	sessions *mocks.MockSessionRepository
	invites  *mocks.MockInviteRepository
	tx       *mocks.MockTransactor
	hasher   *mocks.MockPasswordHasher
	clock    time.Time
	random   []string
}

// newEnv собирает сервис на моках. Конструктор считает фиктивный хеш —
// это ожидание ставится здесь же.
func newEnv(t *testing.T) *env {
	t.Helper()
	ctrl := gomock.NewController(t)
	e := &env{
		users:    mocks.NewMockUserRepository(ctrl),
		sessions: mocks.NewMockSessionRepository(ctrl),
		invites:  mocks.NewMockInviteRepository(ctrl),
		tx:       mocks.NewMockTransactor(ctrl),
		hasher:   mocks.NewMockPasswordHasher(ctrl),
		clock:    now,
	}
	e.hasher.EXPECT().Hash(gomock.Any()).Return(dummyHash, nil)
	// Транзакция «выполняет» fn сразу, как настоящая.
	e.tx.EXPECT().WithinTx(gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).
		AnyTimes()

	svc, err := auth.NewService(auth.Deps{
		Users: e.users, Sessions: e.sessions, Invites: e.invites, Tx: e.tx, Hasher: e.hasher,
		Now: func() time.Time { return e.clock },
		Random: func(n int) (string, error) {
			if len(e.random) == 0 {
				return strings.Repeat("r", n), nil
			}
			v := e.random[0]
			e.random = e.random[1:]
			return v, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	e.svc = svc
	return e
}

func fieldErrors(t *testing.T, err error) map[string]error {
	t.Helper()
	var ve *user.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error %v is not a ValidationError", err)
	}
	return ve.Fields
}

func TestNewService(t *testing.T) {
	if _, err := auth.NewService(auth.Deps{}); err == nil {
		t.Error("NewService without deps must fail")
	}

	ctrl := gomock.NewController(t)
	h := mocks.NewMockPasswordHasher(ctrl)
	h.EXPECT().Hash(gomock.Any()).Return("", errDB)
	_, err := auth.NewService(auth.Deps{
		Users: mocks.NewMockUserRepository(ctrl), Sessions: mocks.NewMockSessionRepository(ctrl),
		Invites: mocks.NewMockInviteRepository(ctrl), Tx: mocks.NewMockTransactor(ctrl), Hasher: h,
	})
	if !errors.Is(err, errDB) {
		t.Errorf("NewService with failing hasher = %v", err)
	}
}

func TestRandomStringAndHashToken(t *testing.T) {
	a, err := auth.RandomString(32)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := auth.RandomString(32)
	if len(a) != 43 || a == b || strings.ContainsAny(a, "+/=") {
		t.Errorf("RandomString(32) = %q, %q: want distinct 43-char base64url", a, b)
	}
	if h := auth.HashToken("x"); len(h) != 32 {
		t.Errorf("HashToken length %d, want 32", len(h))
	}
}

// --- регистрация ---

func validRegister() auth.RegisterInput {
	return auth.RegisterInput{
		InviteCode: inviteCode, Login: "  Masha ", Name: " Маша Петрова ", Email: " masha@example.org ",
		Password: "correct-horse",
	}
}

func TestRegister_Success(t *testing.T) {
	e := newEnv(t)
	e.random = []string{token}
	inv := user.Invite{ID: 7, Code: inviteCode, CreatedBy: 1}
	masha := user.User{ID: 3, Login: "masha", Name: "Маша Петрова", Email: "masha@example.org", PasswordHash: "$h"}

	gomock.InOrder(
		e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(inv, nil),
		e.hasher.EXPECT().Hash("correct-horse").Return("$h", nil),
		e.invites.EXPECT().LockActiveByCode(gomock.Any(), inviteCode).Return(inv, nil),
		e.users.EXPECT().Create(gomock.Any(), user.User{
			Login: "masha", Name: "Маша Петрова", Email: "masha@example.org", PasswordHash: "$h",
		}).Return(masha, nil),
		e.invites.EXPECT().MarkUsed(gomock.Any(), int64(7), int64(3), now).Return(nil),
		e.sessions.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, s user.Session) (user.Session, error) {
				if s.UserID != 3 || string(s.TokenHash) != string(auth.HashToken(token)) ||
					!s.ExpiresAt.Equal(now.Add(user.SessionTTL)) || !s.LastSeenAt.Equal(now) {
					t.Errorf("session to create = %+v", s)
				}
				s.ID = 10
				return s, nil
			}),
	)

	got, err := e.svc.Register(ctxTest, validRegister())
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if got.User.ID != 3 || got.Session.ID != 10 || got.Token != token {
		t.Errorf("Register = %+v", got)
	}
}

func TestRegister_ValidationFailsBeforeAnyIO(t *testing.T) {
	e := newEnv(t)
	in := auth.RegisterInput{InviteCode: inviteCode, Login: "a-b", Name: "  ", Email: "bad", Password: "short"}

	_, err := e.svc.Register(ctxTest, in)
	fields := fieldErrors(t, err)
	want := map[string]error{
		"login": field.ErrInvalidFormat, "name": field.ErrRequired,
		"email": field.ErrInvalidFormat, "password": field.ErrTooShort,
	}
	for name, wantErr := range want {
		if !errors.Is(fields[name], wantErr) {
			t.Errorf("field %s = %v, want %v", name, fields[name], wantErr)
		}
	}

	in = validRegister()
	in.Password = strings.Repeat("ж", 37) // 74 байта
	_, err = e.svc.Register(ctxTest, in)
	if !errors.Is(fieldErrors(t, err)["password"], field.ErrTooLong) {
		t.Errorf("password over 72 bytes: %v", err)
	}
}

func TestRegister_InviteInvalid(t *testing.T) {
	used := now
	cases := map[string]struct {
		code  string
		setup func(e *env)
	}{
		"bad format": {code: "short", setup: func(*env) {}},
		"not found": {code: inviteCode, setup: func(e *env) {
			e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{}, user.ErrNotFound)
		}},
		"used": {code: inviteCode, setup: func(e *env) {
			e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{UsedBy: 2, UsedAt: &used}, nil)
		}},
		"revoked": {code: inviteCode, setup: func(e *env) {
			e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{RevokedAt: &used}, nil)
		}},
		"used between check and lock": {code: inviteCode, setup: func(e *env) {
			e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7}, nil)
			e.hasher.EXPECT().Hash(gomock.Any()).Return("$h", nil)
			e.invites.EXPECT().LockActiveByCode(gomock.Any(), inviteCode).Return(user.Invite{}, user.ErrInviteInvalid)
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			tc.setup(e)
			in := validRegister()
			in.InviteCode = tc.code
			if _, err := e.svc.Register(ctxTest, in); !errors.Is(err, user.ErrInviteInvalid) {
				t.Errorf("Register = %v, want ErrInviteInvalid", err)
			}
		})
	}
}

func TestRegister_LoginTakenKeepsInvite(t *testing.T) {
	e := newEnv(t)
	e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7}, nil)
	e.hasher.EXPECT().Hash(gomock.Any()).Return("$h", nil)
	e.invites.EXPECT().LockActiveByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7}, nil)
	e.users.EXPECT().Create(gomock.Any(), gomock.Any()).Return(user.User{}, user.ErrLoginTaken)
	// MarkUsed и создание сессии не вызываются: транзакция откатывается.

	if _, err := e.svc.Register(ctxTest, validRegister()); !errors.Is(err, user.ErrLoginTaken) {
		t.Errorf("Register = %v, want ErrLoginTaken", err)
	}
}

func TestRegister_InfrastructureErrors(t *testing.T) {
	t.Run("invite lookup", func(t *testing.T) {
		e := newEnv(t)
		e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{}, errDB)
		if _, err := e.svc.Register(ctxTest, validRegister()); !errors.Is(err, errDB) {
			t.Errorf("Register = %v", err)
		}
	})
	t.Run("hash", func(t *testing.T) {
		e := newEnv(t)
		e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7}, nil)
		e.hasher.EXPECT().Hash(gomock.Any()).Return("", errDB)
		if _, err := e.svc.Register(ctxTest, validRegister()); !errors.Is(err, errDB) {
			t.Errorf("Register = %v", err)
		}
	})
	t.Run("random", func(t *testing.T) {
		e := newEnv(t)
		// Второй конструктор снова считает фиктивный хеш, затем — хеш пароля.
		e.hasher.EXPECT().Hash(gomock.Any()).Return("$h", nil).Times(2)
		svc, err := auth.NewService(auth.Deps{
			Users: e.users, Sessions: e.sessions, Invites: e.invites, Tx: e.tx, Hasher: e.hasher,
			Random: func(int) (string, error) { return "", errDB },
		})
		if err != nil {
			t.Fatal(err)
		}
		e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7}, nil)
		if _, err := svc.Register(ctxTest, validRegister()); !errors.Is(err, errDB) {
			t.Errorf("Register = %v", err)
		}
	})
	t.Run("mark used", func(t *testing.T) {
		e := newEnv(t)
		e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7}, nil)
		e.hasher.EXPECT().Hash(gomock.Any()).Return("$h", nil)
		e.invites.EXPECT().LockActiveByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7}, nil)
		e.users.EXPECT().Create(gomock.Any(), gomock.Any()).Return(user.User{ID: 3}, nil)
		e.invites.EXPECT().MarkUsed(gomock.Any(), int64(7), int64(3), now).Return(errDB)
		if _, err := e.svc.Register(ctxTest, validRegister()); !errors.Is(err, errDB) {
			t.Errorf("Register = %v", err)
		}
	})
	t.Run("session", func(t *testing.T) {
		e := newEnv(t)
		e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7}, nil)
		e.hasher.EXPECT().Hash(gomock.Any()).Return("$h", nil)
		e.invites.EXPECT().LockActiveByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7}, nil)
		e.users.EXPECT().Create(gomock.Any(), gomock.Any()).Return(user.User{ID: 3}, nil)
		e.invites.EXPECT().MarkUsed(gomock.Any(), int64(7), int64(3), now).Return(nil)
		e.sessions.EXPECT().Create(gomock.Any(), gomock.Any()).Return(user.Session{}, errDB)
		if _, err := e.svc.Register(ctxTest, validRegister()); !errors.Is(err, errDB) {
			t.Errorf("Register = %v", err)
		}
	})
}

// --- вход ---

func TestLogin_Success(t *testing.T) {
	e := newEnv(t)
	e.random = []string{token}
	e.users.EXPECT().ByLogin(gomock.Any(), "anna").Return(anna, nil)
	e.hasher.EXPECT().Compare(annaHash, "pw-12345678").Return(nil)
	e.sessions.EXPECT().Create(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, s user.Session) (user.Session, error) {
			if s.UserID != anna.ID || string(s.TokenHash) != string(auth.HashToken(token)) {
				t.Errorf("session to create = %+v", s)
			}
			s.ID = 5
			return s, nil
		})

	got, err := e.svc.Login(ctxTest, "  ANNA ", "pw-12345678")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if got.User.ID != anna.ID || got.Session.ID != 5 || got.Token != token {
		t.Errorf("Login = %+v", got)
	}
}

// Нет пользователя и неверный пароль дают одну и ту же ошибку, и в обоих
// случаях выполняется ровно одна сверка bcrypt.
func TestLogin_SameErrorForUnknownUserAndWrongPassword(t *testing.T) {
	t.Run("unknown login compares with dummy hash", func(t *testing.T) {
		e := newEnv(t)
		e.users.EXPECT().ByLogin(gomock.Any(), "ghost").Return(user.User{}, user.ErrNotFound)
		e.hasher.EXPECT().Compare(dummyHash, "pw-12345678").Return(user.ErrInvalidCredentials).Times(1)
		_, err := e.svc.Login(ctxTest, "ghost", "pw-12345678")
		if !errors.Is(err, user.ErrInvalidCredentials) || errors.Is(err, user.ErrNotFound) {
			t.Errorf("Login(unknown) = %v, want exactly ErrInvalidCredentials", err)
		}
	})
	t.Run("wrong password", func(t *testing.T) {
		e := newEnv(t)
		e.users.EXPECT().ByLogin(gomock.Any(), "anna").Return(anna, nil)
		e.hasher.EXPECT().Compare(annaHash, "wrong-pass").Return(user.ErrInvalidCredentials).Times(1)
		_, err := e.svc.Login(ctxTest, "anna", "wrong-pass")
		if !errors.Is(err, user.ErrInvalidCredentials) {
			t.Errorf("Login(wrong password) = %v", err)
		}
	})
}

func TestLogin_InvalidInputUsesDummyCompare(t *testing.T) {
	cases := map[string][2]string{
		"empty login":       {"   ", "pw-12345678"},
		"empty password":    {"anna", ""},
		"password too long": {"anna", strings.Repeat("x", 73)},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			// Пароль не передаётся в bcrypt: он заведомо невалиден.
			e.hasher.EXPECT().Compare(dummyHash, gomock.Not(in[1])).Return(user.ErrInvalidCredentials).Times(1)
			if _, err := e.svc.Login(ctxTest, in[0], in[1]); !errors.Is(err, user.ErrInvalidCredentials) {
				t.Errorf("Login = %v", err)
			}
		})
	}
}

func TestLogin_InfrastructureErrors(t *testing.T) {
	t.Run("lookup", func(t *testing.T) {
		e := newEnv(t)
		e.users.EXPECT().ByLogin(gomock.Any(), "anna").Return(user.User{}, errDB)
		if _, err := e.svc.Login(ctxTest, "anna", "pw-12345678"); !errors.Is(err, errDB) {
			t.Errorf("Login = %v", err)
		}
	})
	t.Run("broken hash", func(t *testing.T) {
		e := newEnv(t)
		e.users.EXPECT().ByLogin(gomock.Any(), "anna").Return(anna, nil)
		e.hasher.EXPECT().Compare(annaHash, "pw-12345678").Return(errDB)
		_, err := e.svc.Login(ctxTest, "anna", "pw-12345678")
		if !errors.Is(err, errDB) || errors.Is(err, user.ErrInvalidCredentials) {
			t.Errorf("Login = %v", err)
		}
	})
	t.Run("session", func(t *testing.T) {
		e := newEnv(t)
		e.users.EXPECT().ByLogin(gomock.Any(), "anna").Return(anna, nil)
		e.hasher.EXPECT().Compare(annaHash, "pw-12345678").Return(nil)
		e.sessions.EXPECT().Create(gomock.Any(), gomock.Any()).Return(user.Session{}, errDB)
		if _, err := e.svc.Login(ctxTest, "anna", "pw-12345678"); !errors.Is(err, errDB) {
			t.Errorf("Login = %v", err)
		}
	})
}

// --- сессии ---

func TestAuthenticate(t *testing.T) {
	fresh := user.Session{ID: 5, UserID: 1, LastSeenAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}

	t.Run("empty token", func(t *testing.T) {
		e := newEnv(t)
		if _, _, err := e.svc.Authenticate(ctxTest, ""); !errors.Is(err, user.ErrUnauthorized) {
			t.Errorf("Authenticate = %v", err)
		}
	})
	t.Run("unknown token", func(t *testing.T) {
		e := newEnv(t)
		e.sessions.EXPECT().ByTokenHash(gomock.Any(), auth.HashToken(token)).Return(user.Session{}, user.ErrNotFound)
		if _, _, err := e.svc.Authenticate(ctxTest, token); !errors.Is(err, user.ErrUnauthorized) {
			t.Errorf("Authenticate = %v", err)
		}
	})
	t.Run("lookup error", func(t *testing.T) {
		e := newEnv(t)
		e.sessions.EXPECT().ByTokenHash(gomock.Any(), gomock.Any()).Return(user.Session{}, errDB)
		if _, _, err := e.svc.Authenticate(ctxTest, token); !errors.Is(err, errDB) {
			t.Errorf("Authenticate = %v", err)
		}
	})
	t.Run("expired session is deleted", func(t *testing.T) {
		e := newEnv(t)
		expired := user.Session{ID: 5, UserID: 1, LastSeenAt: now.Add(-31 * 24 * time.Hour), ExpiresAt: now}
		e.sessions.EXPECT().ByTokenHash(gomock.Any(), gomock.Any()).Return(expired, nil)
		e.sessions.EXPECT().Delete(gomock.Any(), int64(5)).Return(nil)
		if _, _, err := e.svc.Authenticate(ctxTest, token); !errors.Is(err, user.ErrUnauthorized) {
			t.Errorf("Authenticate = %v", err)
		}
	})
	t.Run("user gone", func(t *testing.T) {
		e := newEnv(t)
		e.sessions.EXPECT().ByTokenHash(gomock.Any(), gomock.Any()).Return(fresh, nil)
		e.users.EXPECT().ByID(gomock.Any(), int64(1)).Return(user.User{}, user.ErrNotFound)
		if _, _, err := e.svc.Authenticate(ctxTest, token); !errors.Is(err, user.ErrUnauthorized) {
			t.Errorf("Authenticate = %v", err)
		}
	})
	t.Run("user lookup error", func(t *testing.T) {
		e := newEnv(t)
		e.sessions.EXPECT().ByTokenHash(gomock.Any(), gomock.Any()).Return(fresh, nil)
		e.users.EXPECT().ByID(gomock.Any(), int64(1)).Return(user.User{}, errDB)
		if _, _, err := e.svc.Authenticate(ctxTest, token); !errors.Is(err, errDB) {
			t.Errorf("Authenticate = %v", err)
		}
	})
	t.Run("fresh session is not renewed", func(t *testing.T) {
		e := newEnv(t)
		e.sessions.EXPECT().ByTokenHash(gomock.Any(), gomock.Any()).Return(fresh, nil)
		e.users.EXPECT().ByID(gomock.Any(), int64(1)).Return(anna, nil)
		p, renewed, err := e.svc.Authenticate(ctxTest, token)
		if err != nil || renewed || p.User.ID != 1 || p.Session.ID != 5 {
			t.Errorf("Authenticate = %+v, %v, %v", p, renewed, err)
		}
	})
	t.Run("day-old session is renewed", func(t *testing.T) {
		e := newEnv(t)
		old := user.Session{ID: 5, UserID: 1, LastSeenAt: now.Add(-25 * time.Hour), ExpiresAt: now.Add(time.Hour)}
		e.sessions.EXPECT().ByTokenHash(gomock.Any(), gomock.Any()).Return(old, nil)
		e.users.EXPECT().ByID(gomock.Any(), int64(1)).Return(anna, nil)
		e.sessions.EXPECT().Touch(gomock.Any(), int64(5), now, now.Add(user.SessionTTL)).Return(nil)
		p, renewed, err := e.svc.Authenticate(ctxTest, token)
		if err != nil || !renewed || !p.Session.ExpiresAt.Equal(now.Add(user.SessionTTL)) {
			t.Errorf("Authenticate = %+v, %v, %v", p, renewed, err)
		}
	})
	t.Run("renew error", func(t *testing.T) {
		e := newEnv(t)
		old := user.Session{ID: 5, UserID: 1, LastSeenAt: now.Add(-25 * time.Hour), ExpiresAt: now.Add(time.Hour)}
		e.sessions.EXPECT().ByTokenHash(gomock.Any(), gomock.Any()).Return(old, nil)
		e.users.EXPECT().ByID(gomock.Any(), int64(1)).Return(anna, nil)
		e.sessions.EXPECT().Touch(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errDB)
		if _, _, err := e.svc.Authenticate(ctxTest, token); !errors.Is(err, errDB) {
			t.Errorf("Authenticate = %v", err)
		}
	})
}

func TestLogoutAndCleanup(t *testing.T) {
	e := newEnv(t)
	e.sessions.EXPECT().Delete(gomock.Any(), int64(5)).Return(nil)
	if err := e.svc.Logout(ctxTest, 5); err != nil {
		t.Errorf("Logout = %v", err)
	}
	e.sessions.EXPECT().Delete(gomock.Any(), int64(6)).Return(errDB)
	if err := e.svc.Logout(ctxTest, 6); !errors.Is(err, errDB) {
		t.Errorf("Logout = %v", err)
	}

	e.sessions.EXPECT().DeleteExpired(gomock.Any(), now).Return(int64(3), nil)
	if n, err := e.svc.DeleteExpiredSessions(ctxTest); n != 3 || err != nil {
		t.Errorf("DeleteExpiredSessions = %d, %v", n, err)
	}
	e.sessions.EXPECT().DeleteExpired(gomock.Any(), now).Return(int64(0), errDB)
	if _, err := e.svc.DeleteExpiredSessions(ctxTest); !errors.Is(err, errDB) {
		t.Errorf("DeleteExpiredSessions = %v", err)
	}
}

func TestActiveSessions(t *testing.T) {
	e := newEnv(t)
	// Пустой список — без запроса.
	if got, err := e.svc.ActiveSessions(ctxTest, nil); got != nil || err != nil {
		t.Errorf("ActiveSessions(nil) = %v, %v", got, err)
	}

	e.sessions.EXPECT().ActiveIDs(gomock.Any(), []int64{1, 2, 3}, now).Return([]int64{3, 1}, nil)
	got, err := e.svc.ActiveSessions(ctxTest, []int64{1, 2, 3})
	if err != nil || len(got) != 2 || got[0] != 3 || got[1] != 1 {
		t.Errorf("ActiveSessions = %v, %v", got, err)
	}

	e.sessions.EXPECT().ActiveIDs(gomock.Any(), []int64{4}, now).Return(nil, errDB)
	if _, err := e.svc.ActiveSessions(ctxTest, []int64{4}); !errors.Is(err, errDB) {
		t.Errorf("ActiveSessions = %v", err)
	}
}

// --- профиль ---

func ptr(s string) *string { return &s }

func TestMeAndUpdateMe(t *testing.T) {
	e := newEnv(t)
	e.users.EXPECT().ByID(gomock.Any(), int64(1)).Return(anna, nil)
	if u, err := e.svc.Me(ctxTest, 1); err != nil || u.ID != 1 {
		t.Errorf("Me = %+v, %v", u, err)
	}
	e.users.EXPECT().ByID(gomock.Any(), int64(2)).Return(user.User{}, user.ErrNotFound)
	if _, err := e.svc.Me(ctxTest, 2); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("Me = %v", err)
	}

	// Только переданные поля, нормализованные; пустой email очищает.
	e.users.EXPECT().UpdateProfile(gomock.Any(), int64(1), user.ProfileUpdate{Name: ptr("Аня"), Email: ptr("")}).
		Return(anna, nil)
	if _, err := e.svc.UpdateMe(ctxTest, 1, auth.ProfileInput{Name: ptr("  Аня "), Email: ptr("  ")}); err != nil {
		t.Errorf("UpdateMe = %v", err)
	}
	e.users.EXPECT().UpdateProfile(gomock.Any(), int64(1), user.ProfileUpdate{Email: ptr("a@b.org")}).
		Return(anna, nil)
	if _, err := e.svc.UpdateMe(ctxTest, 1, auth.ProfileInput{Email: ptr("a@b.org")}); err != nil {
		t.Errorf("UpdateMe = %v", err)
	}

	_, err := e.svc.UpdateMe(ctxTest, 1, auth.ProfileInput{Name: ptr(" "), Email: ptr("bad")})
	fields := fieldErrors(t, err)
	if !errors.Is(fields["name"], field.ErrRequired) || !errors.Is(fields["email"], field.ErrInvalidFormat) {
		t.Errorf("UpdateMe validation = %v", fields)
	}

	// Пустое изменение — просто текущий профиль.
	e.users.EXPECT().ByID(gomock.Any(), int64(1)).Return(anna, nil)
	if _, err := e.svc.UpdateMe(ctxTest, 1, auth.ProfileInput{}); err != nil {
		t.Errorf("UpdateMe(empty) = %v", err)
	}

	e.users.EXPECT().UpdateProfile(gomock.Any(), int64(1), gomock.Any()).Return(user.User{}, errDB)
	if _, err := e.svc.UpdateMe(ctxTest, 1, auth.ProfileInput{Name: ptr("Аня")}); !errors.Is(err, errDB) {
		t.Errorf("UpdateMe = %v", err)
	}
}

// --- пользователи ---

func TestSearchUsers_Pagination(t *testing.T) {
	e := newEnv(t)
	page1 := []user.User{{ID: 2, Name: "Борис"}, {ID: 3, Name: "Вера"}, {ID: 4, Name: "Глеб"}}
	e.users.EXPECT().Search(gomock.Any(), user.UserSearch{ExcludeID: 1, Query: "р", Limit: 3}).Return(page1, nil)

	got, err := e.svc.SearchUsers(ctxTest, 1, " р ", 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.NextCursor == "" {
		t.Fatalf("page 1 = %+v", got)
	}

	e.users.EXPECT().Search(gomock.Any(), user.UserSearch{
		ExcludeID: 1, Query: "р", Limit: 3, After: &user.UserKey{Name: "Вера", ID: 3},
	}).Return([]user.User{{ID: 4, Name: "Глеб"}}, nil)
	got, err = e.svc.SearchUsers(ctxTest, 1, "р", 2, got.NextCursor)
	if err != nil || len(got.Items) != 1 || got.NextCursor != "" {
		t.Fatalf("page 2 = %+v, %v", got, err)
	}
}

func TestSearchUsers_LimitsAndErrors(t *testing.T) {
	e := newEnv(t)
	e.users.EXPECT().Search(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, s user.UserSearch) ([]user.User, error) {
			if s.Limit != auth.DefaultPageLimit+1 {
				t.Errorf("default limit: got %d", s.Limit)
			}
			return nil, nil
		})
	if _, err := e.svc.SearchUsers(ctxTest, 1, "", 0, ""); err != nil {
		t.Error(err)
	}
	e.users.EXPECT().Search(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, s user.UserSearch) ([]user.User, error) {
			if s.Limit != auth.MaxPageLimit+1 {
				t.Errorf("max limit: got %d", s.Limit)
			}
			return nil, errDB
		})
	if _, err := e.svc.SearchUsers(ctxTest, 1, "", 1000, ""); !errors.Is(err, errDB) {
		t.Errorf("SearchUsers = %v", err)
	}

	for _, bad := range []string{"!!!", "e30", "eyJrIjoiaSIsImkiOjF9"} { // мусор, {}, курсор инвайтов
		if _, err := e.svc.SearchUsers(ctxTest, 1, "", 10, bad); !errors.Is(err, auth.ErrInvalidCursor) {
			t.Errorf("cursor %q: %v, want ErrInvalidCursor", bad, err)
		}
	}
}

func TestUsersByIDs(t *testing.T) {
	e := newEnv(t)
	e.users.EXPECT().ByIDs(gomock.Any(), []int64{3, 1}).Return([]user.User{{ID: 3}, {ID: 1}}, nil)
	got, err := e.svc.UsersByIDs(ctxTest, []int64{3, 1, 3, 0})
	if err != nil || len(got) != 2 || got[0].ID != 3 {
		t.Errorf("UsersByIDs = %+v, %v", got, err)
	}
	if got, err := e.svc.UsersByIDs(ctxTest, []int64{0}); err != nil || got == nil || len(got) != 0 {
		t.Errorf("UsersByIDs(nothing) = %#v, %v", got, err)
	}
	e.users.EXPECT().ByIDs(gomock.Any(), gomock.Any()).Return(nil, errDB)
	if _, err := e.svc.UsersByIDs(ctxTest, []int64{5}); !errors.Is(err, errDB) {
		t.Errorf("UsersByIDs = %v", err)
	}
}

// --- инвайты ---

func TestCreateInvite(t *testing.T) {
	e := newEnv(t)
	e.random = []string{"bmV3SW52aXRlQ29kZTAy"}
	e.invites.EXPECT().Create(gomock.Any(), int64(1), "bmV3SW52aXRlQ29kZTAy").Return(user.Invite{ID: 8}, nil)
	if inv, err := e.svc.CreateInvite(ctxTest, 1); err != nil || inv.ID != 8 {
		t.Errorf("CreateInvite = %+v, %v", inv, err)
	}
	e.invites.EXPECT().Create(gomock.Any(), int64(1), gomock.Any()).Return(user.Invite{}, user.ErrInviteLimit)
	if _, err := e.svc.CreateInvite(ctxTest, 1); !errors.Is(err, user.ErrInviteLimit) {
		t.Errorf("CreateInvite = %v", err)
	}
}

func TestCreateInvite_RealCodeMatchesSchema(t *testing.T) {
	code, err := auth.RandomString(16)
	if err != nil {
		t.Fatal(err)
	}
	if len(code) < 16 || len(code) > 64 || strings.Trim(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-") != "" {
		t.Errorf("invite code %q does not match ^[A-Za-z0-9_-]{16,64}$", code)
	}
}

func TestListInvites(t *testing.T) {
	e := newEnv(t)
	items := []user.InviteWithUser{{Invite: user.Invite{ID: 9}}, {Invite: user.Invite{ID: 8}}, {Invite: user.Invite{ID: 7}}}
	e.invites.EXPECT().ListByCreator(gomock.Any(), int64(1), int64(0), 3).Return(items, nil)
	page, err := e.svc.ListInvites(ctxTest, 1, 2, "")
	if err != nil || len(page.Items) != 2 || page.NextCursor == "" {
		t.Fatalf("page 1 = %+v, %v", page, err)
	}
	e.invites.EXPECT().ListByCreator(gomock.Any(), int64(1), int64(8), 3).Return(items[2:], nil)
	page, err = e.svc.ListInvites(ctxTest, 1, 2, page.NextCursor)
	if err != nil || len(page.Items) != 1 || page.NextCursor != "" {
		t.Fatalf("page 2 = %+v, %v", page, err)
	}
	if _, err := e.svc.ListInvites(ctxTest, 1, 2, "garbage!"); !errors.Is(err, auth.ErrInvalidCursor) {
		t.Errorf("bad cursor: %v", err)
	}
	e.invites.EXPECT().ListByCreator(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, errDB)
	if _, err := e.svc.ListInvites(ctxTest, 1, 0, ""); !errors.Is(err, errDB) {
		t.Errorf("ListInvites = %v", err)
	}
}

func TestRevokeInvite(t *testing.T) {
	e := newEnv(t)
	e.invites.EXPECT().Revoke(gomock.Any(), int64(7), int64(1), now).Return(nil)
	if err := e.svc.RevokeInvite(ctxTest, 1, 7); err != nil {
		t.Errorf("RevokeInvite = %v", err)
	}
	for _, repoErr := range []error{user.ErrNotFound, user.ErrInviteUsed} {
		e.invites.EXPECT().Revoke(gomock.Any(), int64(7), int64(1), now).Return(repoErr)
		if err := e.svc.RevokeInvite(ctxTest, 1, 7); !errors.Is(err, repoErr) {
			t.Errorf("RevokeInvite = %v, want %v", err, repoErr)
		}
	}
	if err := e.svc.RevokeInvite(ctxTest, 1, 0); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("RevokeInvite(0) = %v", err)
	}
}

func TestInvitePreview(t *testing.T) {
	e := newEnv(t)
	e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7, CreatedBy: 1}, nil)
	e.users.EXPECT().ByID(gomock.Any(), int64(1)).Return(anna, nil)
	if name, err := e.svc.InvitePreview(ctxTest, inviteCode); err != nil || name != anna.Name {
		t.Errorf("InvitePreview = %q, %v", name, err)
	}

	used := now
	e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{UsedAt: &used}, nil)
	if _, err := e.svc.InvitePreview(ctxTest, inviteCode); !errors.Is(err, user.ErrInviteInvalid) {
		t.Errorf("used invite: %v", err)
	}
	if _, err := e.svc.InvitePreview(ctxTest, "bad code"); !errors.Is(err, user.ErrInviteInvalid) {
		t.Errorf("bad code: %v", err)
	}
	e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7, CreatedBy: 9}, nil)
	e.users.EXPECT().ByID(gomock.Any(), int64(9)).Return(user.User{}, user.ErrNotFound)
	if _, err := e.svc.InvitePreview(ctxTest, inviteCode); !errors.Is(err, user.ErrInviteInvalid) {
		t.Errorf("inviter gone: %v", err)
	}
	e.invites.EXPECT().ByCode(gomock.Any(), inviteCode).Return(user.Invite{ID: 7, CreatedBy: 1}, nil)
	e.users.EXPECT().ByID(gomock.Any(), int64(1)).Return(user.User{}, errDB)
	if _, err := e.svc.InvitePreview(ctxTest, inviteCode); !errors.Is(err, errDB) {
		t.Errorf("inviter lookup error: %v", err)
	}
}

// --- администратор ---

func TestCreateUser(t *testing.T) {
	e := newEnv(t)
	e.hasher.EXPECT().Hash("correct-horse").Return("$h", nil)
	e.users.EXPECT().Create(gomock.Any(), user.User{Login: "anna", Name: "Анна", PasswordHash: "$h"}).Return(anna, nil)
	if u, err := e.svc.CreateUser(ctxTest, " Anna ", " Анна ", "", "correct-horse"); err != nil || u.ID != 1 {
		t.Errorf("CreateUser = %+v, %v", u, err)
	}

	if _, err := e.svc.CreateUser(ctxTest, "a", "Анна", "", "correct-horse"); !errors.Is(fieldErrors(t, err)["login"], field.ErrTooShort) {
		t.Errorf("CreateUser(short login) = %v", err)
	}

	e.hasher.EXPECT().Hash(gomock.Any()).Return("$h", nil)
	e.users.EXPECT().Create(gomock.Any(), gomock.Any()).Return(user.User{}, user.ErrLoginTaken)
	if _, err := e.svc.CreateUser(ctxTest, "anna", "Анна", "", "correct-horse"); !errors.Is(err, user.ErrLoginTaken) {
		t.Errorf("CreateUser(taken) = %v", err)
	}

	e.hasher.EXPECT().Hash(gomock.Any()).Return("", errDB)
	if _, err := e.svc.CreateUser(ctxTest, "anna", "Анна", "", "correct-horse"); !errors.Is(err, errDB) {
		t.Errorf("CreateUser(hash error) = %v", err)
	}
}

func TestResetPassword(t *testing.T) {
	e := newEnv(t)
	gomock.InOrder(
		e.users.EXPECT().ByLogin(gomock.Any(), "anna").Return(anna, nil),
		e.hasher.EXPECT().Hash("new-password").Return("$new", nil),
		e.users.EXPECT().SetPasswordHash(gomock.Any(), int64(1), "$new").Return(nil),
		e.sessions.EXPECT().DeleteByUser(gomock.Any(), int64(1)).Return(nil),
	)
	if _, err := e.svc.ResetPassword(ctxTest, "Anna", "new-password"); err != nil {
		t.Errorf("ResetPassword = %v", err)
	}

	if _, err := e.svc.ResetPassword(ctxTest, "anna", "short"); !errors.Is(fieldErrors(t, err)["password"], field.ErrTooShort) {
		t.Errorf("ResetPassword(short) = %v", err)
	}

	e.users.EXPECT().ByLogin(gomock.Any(), "ghost").Return(user.User{}, user.ErrNotFound)
	if _, err := e.svc.ResetPassword(ctxTest, "ghost", "new-password"); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("ResetPassword(unknown) = %v", err)
	}

	e.users.EXPECT().ByLogin(gomock.Any(), "anna").Return(anna, nil)
	e.hasher.EXPECT().Hash(gomock.Any()).Return("", errDB)
	if _, err := e.svc.ResetPassword(ctxTest, "anna", "new-password"); !errors.Is(err, errDB) {
		t.Errorf("ResetPassword(hash error) = %v", err)
	}

	e.users.EXPECT().ByLogin(gomock.Any(), "anna").Return(anna, nil)
	e.hasher.EXPECT().Hash(gomock.Any()).Return("$new", nil)
	e.users.EXPECT().SetPasswordHash(gomock.Any(), int64(1), "$new").Return(nil)
	e.sessions.EXPECT().DeleteByUser(gomock.Any(), int64(1)).Return(errDB)
	if _, err := e.svc.ResetPassword(ctxTest, "anna", "new-password"); !errors.Is(err, errDB) {
		t.Errorf("ResetPassword(sessions error) = %v", err)
	}
}

func TestValidationErrorMessage(t *testing.T) {
	err := user.Fields(map[string]error{"b": field.ErrTooLong, "a": field.ErrRequired, "c": nil})
	if err == nil || err.Error() != "validation failed: a: value is required, b: value is too long" {
		t.Errorf("ValidationError = %v", err)
	}
	if user.Fields(map[string]error{"a": nil}) != nil {
		t.Error("no errors must give nil")
	}
}
