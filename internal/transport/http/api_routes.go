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
	// Calls — идущие звонки для поля Chat.call (usecase call.Service); nil —
	// call всегда null.
	Calls handler.CallSummaries
	// Guests — проверка токена гостя для GuestOperations
	// (middleware.GuestAuth); nil — гостевой вход выключен, гость получает 401.
	Guests middleware.GuestAuthenticator
	// GuestLinks — гостевая ссылка звонка (usecase guest.Service); nil —
	// операции ссылки отвечают 501.
	GuestLinks handler.GuestLinkService
	// GuestAccess — страница входа гостя и выдача гостевой сессии (usecase
	// guest.Service); nil — операции отвечают 501.
	GuestAccess handler.GuestService
	// PublicOrigin — origin PUBLIC_URL для проверки Origin; пусто — dev,
	// сверка с Host запроса.
	PublicOrigin string
	// SecureCookies — ставить флаг Secure у cookie сессии (PUBLIC_URL на https).
	SecureCookies bool
	// WSSessions закрывает соединения WebSocket сессии при выходе; nil — не нужно.
	WSSessions handler.SessionCloser
	// RateLimits — лимиты частоты; nil — выключены (RATE_LIMIT_ENABLED=false).
	RateLimits *middleware.RateLimits
}

// registerAPI подключает сгенерированный из контракта роутер (strict-сервер)
// к роутеру сервиса.
//
// Маршруты регистрируются группой на корневом роутере с полными путями
// /api/…; неизвестные пути под /api по-прежнему уходят в /api/* → JSON 404.
// Middleware группы выполняются после выбора маршрута, но до разбора
// параметров и тела: сначала адрес клиента и лимиты по адресу (429), Origin
// (403), сессия (401), лимиты пользователя (429), и только потом 400 за
// кривой запрос.
func registerAPI(r chi.Router, d *APIDeps) {
	if d == nil || d.Auth == nil {
		return
	}
	cookies := middleware.Cookies{Secure: d.SecureCookies}

	api := &handler.API{
		Auth:    handler.NewAuth(d.Auth, cookies, d.WSSessions, d.RateLimits),
		Invites: handler.NewInvites(d.Auth, d.RateLimits),
		Users:   handler.NewUsers(d.Auth),
		// С nil-сервисом группа отвечает 501 сама: nil-указатель на группу
		// оставлять нельзя — её метод на первом уровне перекрывает заглушку.
		ICE:        handler.NewICE(d.ICE),
		Chats:      handler.NewChats(d.Chats, d.Calls),
		GuestLinks: handler.NewGuestLinks(d.GuestLinks),
		Guests:     handler.NewGuests(d.GuestAccess),
	}

	strict := dto.NewStrictHandlerWithOptions(api, nil, dto.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  handler.RequestErrorHandler,
		ResponseErrorHandlerFunc: handler.ResponseErrorHandler,
	})

	r.Group(func(g chi.Router) {
		g.Use(d.RateLimits.Guard)
		g.Use(middleware.Origin(d.PublicOrigin), middleware.Session(d.Auth, d.Guests, cookies))
		g.Use(d.RateLimits.PerUser)
		dto.HandlerWithOptions(strict, dto.ChiServerOptions{
			BaseRouter:       g,
			ErrorHandlerFunc: handler.ParamErrorHandler,
		})
	})
}
