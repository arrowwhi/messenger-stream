package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
)

// RouterDeps — всё, что нужно маршрутам. Собирается в internal/app.
type RouterDeps struct {
	// SPA отдаёт встроенный фронтенд на всех путях, не занятых API.
	SPA http.Handler
	// WS обслуживает WebSocket пользователя на /ws (хаб transport/ws).
	WS http.Handler
	// WSGuest обслуживает WebSocket гостя на /ws/guest; nil — маршрута нет.
	WSGuest http.Handler
	// PublicOrigin — origin PUBLIC_URL для проверки Origin при открытии
	// WebSocket; пусто — dev, сверка с Host запроса.
	PublicOrigin string
	// API — зависимости REST API; nil — только /api/* → 404 (тесты без базы).
	API *APIDeps
}

// RegisterRoutes регистрирует маршруты сервиса на роутере сервера.
//
// /healthz и /ready регистрирует сам сервер инфраструктуры. Порядок разбора
// в chi — от конкретного к общему, поэтому /api/* и служебные адреса не
// попадают в SPA.
func RegisterRoutes(r chi.Router, d RouterDeps) {
	// Неизвестные пути /api считаются в потолок анонимных запросов.
	var notFound http.Handler = http.HandlerFunc(handler.APINotFound)
	if d.API != nil {
		notFound = d.API.RateLimits.NotFound(notFound)
	}
	r.Route("/api", func(api chi.Router) {
		// Здесь — только то, что не нашёл роутер контракта (registerAPI ниже):
		// неизвестный адрес или метод под /api.
		api.NotFound(notFound.ServeHTTP)
		api.MethodNotAllowed(notFound.ServeHTTP)
	})
	registerAPI(r, d.API) // операции контракта: api_routes.go

	// Апгрейд до WebSocket — только GET; другие методы получат 405, а не SPA.
	// Origin проверяется до апгрейда: чужой — 403 без WebSocket.
	requireOrigin := middleware.RequireOrigin(d.PublicOrigin)
	r.Method(http.MethodGet, "/ws", requireOrigin(d.WS))
	if d.WSGuest != nil {
		r.Method(http.MethodGet, "/ws/guest", requireOrigin(d.WSGuest))
	}

	r.Handle("/*", d.SPA)
}
