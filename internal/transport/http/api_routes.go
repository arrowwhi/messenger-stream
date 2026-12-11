package http

import (
	"github.com/go-chi/chi/v5"

	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/usecase/auth"
)

// AuthService — сценарии доступа, нужные API: регистрация, вход, сессии,
// профиль, инвайты, пользователи. Реализует usecase auth.Service.
type AuthService interface {
	handler.AuthService
	handler.InviteService
	handler.UserService
	middleware.Authenticator
}

var _ AuthService = (*auth.Service)(nil)

// APIDeps — зависимости REST API (операции api/openapi.yaml).
type APIDeps struct {
	Auth AuthService
	// ICE — выдача конфигурации ICE (GET /api/calls/ice); nil — операция
	// отвечает 501.
	ICE handler.ICEService
	// Chats — сценарии переписки (usecase chat.Service); nil — операции
	// чатов отвечают 501.
	Chats handler.ChatService
	// Guests — проверка токена гостя для GuestOperations; nil — гостевой вход
	// выключен (до этапа 7), гость получает 401.
	Guests middleware.GuestAuthenticator
	// PublicOrigin — origin PUBLIC_URL для проверки Origin; пусто — dev,
	// сверка с Host запроса.
	PublicOrigin string
	// SecureCookies — ставить флаг Secure у cookie сессии (PUBLIC_URL на https).
	SecureCookies bool
	// WSSessions закрывает соединения WebSocket сессии при выходе; nil — не нужно.
	WSSessions handler.SessionCloser
}

// registerAPI подключает сгенерированный из контракта роутер (strict-сервер)
// к роутеру сервиса.
//
// Маршруты регистрируются группой на корневом роутере с полными путями
// /api/…; неизвестные пути под /api по-прежнему уходят в /api/* → JSON 404.
// Middleware группы выполняются после выбора маршрута, но до разбора
// параметров и тела: сначала Origin (403), затем сессия (401), и только потом
// 400 за кривой запрос.
func registerAPI(r chi.Router, d *APIDeps) {
	if d == nil || d.Auth == nil {
		return
	}
	cookies := middleware.Cookies{Secure: d.SecureCookies}

	api := &handler.API{
		Auth:    handler.NewAuth(d.Auth, cookies, d.WSSessions),
		Invites: handler.NewInvites(d.Auth),
		Users:   handler.NewUsers(d.Auth),
		// С nil-сервисом группа отвечает 501 сама: nil-указатель на группу
		// оставлять нельзя — её метод на первом уровне перекрывает заглушку.
		ICE:   handler.NewICE(d.ICE),
		Chats: handler.NewChats(d.Chats),
	}

	strict := dto.NewStrictHandlerWithOptions(api, nil, dto.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  handler.RequestErrorHandler,
		ResponseErrorHandlerFunc: handler.ResponseErrorHandler,
	})

	r.Group(func(g chi.Router) {
		g.Use(middleware.Origin(d.PublicOrigin), middleware.Session(d.Auth, d.Guests, cookies))
		dto.HandlerWithOptions(strict, dto.ChiServerOptions{
			BaseRouter:       g,
			ErrorHandlerFunc: handler.ParamErrorHandler,
		})
	})
}
