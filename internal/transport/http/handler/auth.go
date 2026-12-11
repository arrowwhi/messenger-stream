package handler

import (
	"context"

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

// Auth — операции register, login, logout, getMe, updateMe.
type Auth struct {
	svc     AuthService
	cookies middleware.Cookies
	ws      SessionCloser // nil — соединения WebSocket не закрываются (тесты без хаба)
}

// NewAuth создаёт группу обработчиков входа и профиля. ws может быть nil.
func NewAuth(svc AuthService, cookies middleware.Cookies, ws SessionCloser) *Auth {
	return &Auth{svc: svc, cookies: cookies, ws: ws}
}

// Register — POST /api/auth/register: аккаунт по инвайту и сразу сессия.
func (h *Auth) Register(ctx context.Context, req dto.RegisterRequestObject) (dto.RegisterResponseObject, error) {
	b := req.Body
	in := auth.RegisterInput{InviteCode: b.InviteCode, Login: b.Login, Name: b.Name, Password: b.Password}
	if b.Email != nil {
		in.Email = string(*b.Email)
	}
	res, err := h.svc.Register(ctx, in)
	if err != nil {
		return nil, err
	}
	cookie := h.cookies.Session(res.Token)
	return dto.Register201JSONResponse{
		Body:    converter.Me(ctx, res.User),
		Headers: dto.Register201ResponseHeaders{SetCookie: &cookie},
	}, nil
}

// Login — POST /api/auth/login.
func (h *Auth) Login(ctx context.Context, req dto.LoginRequestObject) (dto.LoginResponseObject, error) {
	res, err := h.svc.Login(ctx, req.Body.Login, req.Body.Password)
	if err != nil {
		return nil, err
	}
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
