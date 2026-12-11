package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/arrowwhi/messenger-stream/internal/transport/http/handler"
)

// RouterDeps — всё, что нужно маршрутам. Собирается в internal/app.
type RouterDeps struct {
	// SPA отдаёт встроенный фронтенд на всех путях, не занятых API.
	SPA http.Handler
	// WS обслуживает WebSocket на /ws (сейчас — временный эхо-обработчик).
	WS http.Handler
	// API — зависимости REST API; nil — только /api/* → 404 (тесты без базы).
	API *APIDeps
}

// RegisterRoutes регистрирует маршруты сервиса на роутере сервера.
//
// /healthz и /ready регистрирует сам сервер инфраструктуры. Порядок разбора
// в chi — от конкретного к общему, поэтому /api/* и служебные адреса не
// попадают в SPA.
func RegisterRoutes(r chi.Router, d RouterDeps) {
	r.Route("/api", func(api chi.Router) {
		// Здесь — только то, что не нашёл роутер контракта (registerAPI ниже):
		// неизвестный адрес или метод под /api.
		api.NotFound(handler.APINotFound)
		api.MethodNotAllowed(handler.APINotFound)
	})
	registerAPI(r, d.API) // операции контракта: api_routes.go

	// Апгрейд до WebSocket — только GET; другие методы получат 405, а не SPA.
	r.Method(http.MethodGet, "/ws", d.WS)

	r.Handle("/*", d.SPA)
}
