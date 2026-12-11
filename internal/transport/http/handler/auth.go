package handler

import (
	"context"
	"errors"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// AuthService — сценарии регистрации, входа и профиля (usecase auth.Service).
type AuthService interface {
	Register(ctx context.Context, in auth.RegisterInput) (auth.Authenticated, error)
	Login(ctx context.Context, login, password string) (auth.Authenticated, error)
	Logout(ctx context.Context, sessionID int64) error
	Me(ctx context.Context, userID int64) (user.User, error)
	UpdateMe(ctx context.Context, userID int64, in auth.ProfileInput) (user.User, error)
}

// SessionCloser закрывает открытые соединения WebSocket сессии (хаб
// transport/ws) — после выхода из аккаунта.
type SessionCloser interface {
	CloseSession(sessionID int64)
}

// AuthLimiter — лимиты частоты входа и перебора кодов инвайтов (реализует
// middleware.RateLimits; адрес клиента берётся из контекста). Методы *Allowed
// возвращают *middleware.RateLimitedError — ответ 429. BeginLogin резервирует
// попытку входа до проверки пароля; её итог сообщается через LoginAttempt.
type AuthLimiter interface {
	BeginLogin(ctx context.Context, login string) (middleware.LoginAttempt, error)
	InviteAllowed(ctx context.Context) error
	InviteFailed(ctx context.Context)
}

// noLimits — AuthLimiter без ограничений (limits == nil).
type noLimits struct{}

func (noLimits) BeginLogin(context.Context, string) (middleware.LoginAttempt, error) {
	return noAttempt{}, nil
}
func (noLimits) InviteAllowed(context.Context) error { return nil }
func (noLimits) InviteFailed(context.Context)        {}

// noAttempt — попытка входа без лимитов.
type noAttempt struct{}

func (noAttempt) Failed()    {}
func (noAttempt) Succeeded() {}
func (noAttempt) Abort()     {}

// orNoLimits подставляет noLimits вместо nil.
func orNoLimits(l AuthLimiter) AuthLimiter {
	if l == nil {
		return noLimits{}
	}
	return l
}

// isInviteFailure — ошибка означает неверный код инвайта (перебор кодов).
// Register и InvitePreview сводят несуществующий, использованный и отозванный
// инвайт к user.ErrInviteInvalid (404), поэтому другие ошибки не считаются.
func isInviteFailure(err error) bool {
	return errors.Is(err, user.ErrInviteInvalid)
}

// Auth — операции register, login, logout, getMe, updateMe.
type Auth struct {
	svc     AuthService
	cookies middleware.Cookies
	ws      SessionCloser // nil — соединения WebSocket не закрываются (тесты без хаба)
	limits  AuthLimiter
}

// NewAuth создаёт группу обработчиков входа и профиля. ws и limits могут быть
// nil (limits nil — без лимитов частоты).
func NewAuth(svc AuthService, cookies middleware.Cookies, ws SessionCloser, limits AuthLimiter) *Auth {
	return &Auth{svc: svc, cookies: cookies, ws: ws, limits: orNoLimits(limits)}
}

// Register — POST /api/auth/register: аккаунт по инвайту и сразу сессия.
// Адрес, заблокированный за перебор кодов инвайтов, получает 429 до проверки
// кода; недействительный или использованный код считается неудачей.
func (h *Auth) Register(ctx context.Context, req dto.RegisterRequestObject) (dto.RegisterResponseObject, error) {
	if err := h.limits.InviteAllowed(ctx); err != nil {
		return nil, err
	}
	b := req.Body
	in := auth.RegisterInput{InviteCode: b.InviteCode, Login: b.Login, Name: b.Name, Password: b.Password}
	if b.Email != nil {
		in.Email = string(*b.Email)
	}
	res, err := h.svc.Register(ctx, in)
	if err != nil {
		if isInviteFailure(err) {
			h.limits.InviteFailed(ctx)
		}
		return nil, err
	}
	cookie := h.cookies.Session(res.Token)
	return dto.Register201JSONResponse{
		Body:    converter.Me(ctx, res.User),
		Headers: dto.Register201ResponseHeaders{SetCookie: &cookie},
	}, nil
}

// Login — POST /api/auth/login.
//
// Лимиты (AuthLimiter) проверяются и попытка резервируется как неудача до
// пароля: при блокировке — 429 без сверки bcrypt, даже если пароль верный.
// Неудачей остаётся только invalid_credentials — одинаково для существующего
// и несуществующего логина; удачный вход сбрасывает счётчик «логин + адрес»,
// прочие ошибки снимают резерв.
func (h *Auth) Login(ctx context.Context, req dto.LoginRequestObject) (dto.LoginResponseObject, error) {
	attempt, err := h.limits.BeginLogin(ctx, req.Body.Login)
	if err != nil {
		return nil, err
	}
	res, err := h.svc.Login(ctx, req.Body.Login, req.Body.Password)
	switch {
	case errors.Is(err, user.ErrInvalidCredentials):
		attempt.Failed()
		return nil, err
	case err != nil:
		attempt.Abort()
		return nil, err
	}
	attempt.Succeeded()
	cookie := h.cookies.Session(res.Token)
	return dto.Login200JSONResponse{
		Body:    converter.Me(ctx, res.User),
		Headers: dto.Login200ResponseHeaders{SetCookie: &cookie},
	}, nil
}

// Logout — POST /api/auth/logout: закрывает только текущую сессию и стирает cookie.
func (h *Auth) Logout(ctx context.Context, _ dto.LogoutRequestObject) (dto.LogoutResponseObject, error) {
	sess, ok := middleware.SessionFrom(ctx)
	if !ok {
		return nil, user.ErrUnauthorized
	}
	if err := h.svc.Logout(ctx, sess.ID); err != nil {
		return nil, err
	}
	if h.ws != nil {
		h.ws.CloseSession(sess.ID)
	}
	cookie := h.cookies.Clear()
	return dto.Logout204Response{Headers: dto.Logout204ResponseHeaders{SetCookie: &cookie}}, nil
}

// GetMe — GET /api/me.
func (h *Auth) GetMe(ctx context.Context, _ dto.GetMeRequestObject) (dto.GetMeResponseObject, error) {
	me, err := currentUser(ctx)
	if err != nil {
		return nil, err
	}
	u, err := h.svc.Me(ctx, me.ID)
	if err != nil {
		return nil, err
	}
	return dto.GetMe200JSONResponse(converter.Me(ctx, u)), nil
}

// UpdateMe — PATCH /api/me: меняет только переданные поля.
func (h *Auth) UpdateMe(ctx context.Context, req dto.UpdateMeRequestObject) (dto.UpdateMeResponseObject, error) {
	me, err := currentUser(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body.Name == nil && req.Body.Email == nil {
		return nil, BadRequest("Передайте хотя бы одно поле: name или email.")
	}
	u, err := h.svc.UpdateMe(ctx, me.ID, auth.ProfileInput{Name: req.Body.Name, Email: req.Body.Email})
	if err != nil {
		return nil, err
	}
	return dto.UpdateMe200JSONResponse(converter.Me(ctx, u)), nil
}
