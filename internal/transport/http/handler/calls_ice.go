package handler

import (
	"context"
	"net/http"

	"github.com/arrowwhi/messenger-stream/internal/domain/user"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/middleware"
	"github.com/arrowwhi/messenger-stream/internal/usecase/ice"
)

// ICEService — выдача конфигурации ICE (usecase ice.Service).
type ICEService interface {
	Servers(principalID string) (ice.Result, error)
}

// ICE — операция getIceServers.
type ICE struct {
	svc ICEService
}

// NewICE создаёт группу обработчиков ICE.
func NewICE(svc ICEService) *ICE {
	return &ICE{svc: svc}
}

// GetIceServers — GET /api/calls/ice: пользователю (cookie) или гостю
// (Bearer). Без сервиса (группа не подключена) — 501, как у заглушки.
func (h *ICE) GetIceServers(ctx context.Context, _ dto.GetIceServersRequestObject) (dto.GetIceServersResponseObject, error) {
	if h == nil || h.svc == nil {
		return nil, ErrNotImplemented
	}
	principal, err := icePrincipal(ctx)
	if err != nil {
		return nil, err
	}
	res, err := h.svc.Servers(principal)
	if err != nil {
		return nil, err
	}
	return iceResponse(iceConfig(res)), nil
}

// icePrincipal — идентификатор для имени TURN: пользователь из сессии, иначе
// гость; никого — 401.
func icePrincipal(ctx context.Context) (string, error) {
	if u, ok := middleware.UserFrom(ctx); ok {
		return ice.UserPrincipal(u.ID), nil
	}
	if g, ok := middleware.GuestFrom(ctx); ok {
		return ice.GuestPrincipal(g.ID), nil
	}
	return "", user.ErrUnauthorized
}

// iceConfig переводит результат сценария в dto; ice_servers — [], не null.
func iceConfig(res ice.Result) dto.IceConfig {
	out := dto.IceConfig{IceServers: make([]dto.IceServer, 0, len(res.Servers)), Ttl: res.TTLSeconds}
	for _, s := range res.Servers {
		srv := dto.IceServer{Urls: s.URLs}
		if s.Username != "" {
			srv.Username = &s.Username
			srv.Credential = &s.Credential
		}
		out.IceServers = append(out.IceServers, srv)
	}
	return out
}

// iceResponse — ответ 200 с Cache-Control: no-store: в нём учётные данные
// TURN, их не должны сохранять ни браузер, ни прокси.
type iceResponse dto.GetIceServers200JSONResponse

func (r iceResponse) VisitGetIceServersResponse(w http.ResponseWriter) error {
	w.Header().Set("Cache-Control", "no-store")
	return dto.GetIceServers200JSONResponse(r).VisitGetIceServersResponse(w)
}
