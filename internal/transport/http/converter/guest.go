package converter

import (
	"errors"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	"github.com/arrowwhi/messenger-stream/internal/usecase/guest"
)

// Тексты ошибок гостевого доступа для человека.
const (
	MsgGuestLinkInvalid = "Ссылка не работает."
	MsgNotInCall        = "Вы не в звонке."
	MsgRoomFull         = "В звонке уже 5 человек. Попробуйте позже."
	MsgGuestLinkGroup   = "Гостевая ссылка есть только у группового звонка."
)

// GuestError переводит ошибку гостевого доступа (domain/call, usecase/guest)
// в статус и тело ошибки контракта. ok — false, если ошибка незнакомая.
// Чат, недоступный пользователю, и ошибки поля name переводит ChatError.
func GuestError(err error) (status int, body dto.Error, ok bool) {
	switch {
	case errors.Is(err, call.ErrGuestLinkInvalid):
		return http.StatusNotFound, Error(dto.ErrorCodeGuestLinkInvalid, MsgGuestLinkInvalid, nil), true
	case errors.Is(err, guest.ErrLinkNotFound):
		return http.StatusNotFound, Error(dto.ErrorCodeNotFound, MsgNotFound, nil), true
	case errors.Is(err, call.ErrNotInCall):
		return http.StatusForbidden, Error(dto.ErrorCodeNotInCall, MsgNotInCall, nil), true
	case errors.Is(err, call.ErrGroupOnly):
		return http.StatusUnprocessableEntity, Error(dto.ErrorCodeGroupOnly, MsgGuestLinkGroup, nil), true
	case errors.Is(err, call.ErrRoomFull):
		return http.StatusConflict, Error(dto.ErrorCodeRoomFull, MsgRoomFull, nil), true
	}
	return 0, dto.Error{}, false
}

// GuestLinkFull — гостевая ссылка с уже собранным адресом.
func GuestLinkFull(l guest.Link) dto.GuestLink {
	return dto.GuestLink{Token: l.Token, Url: l.URL}
}

// GuestLinkPreview — страница входа гостя.
func GuestLinkPreview(p guest.Preview) dto.GuestLinkPreview {
	participants := make([]dto.CallParticipant, 0, len(p.Participants))
	for _, x := range p.Participants {
		participants = append(participants, CallParticipant(x))
	}
	return dto.GuestLinkPreview{
		ChatTitle:    p.ChatTitle,
		Count:        len(participants),
		Capacity:     dto.GuestLinkPreviewCapacityN5,
		Participants: participants,
	}
}

// GuestSession — выданная гостю сессия.
func GuestSession(s guest.Session) dto.GuestSession {
	return dto.GuestSession{
		GuestToken: s.Token,
		Peer:       CallPeer(s.Peer),
		CallId:     openapi_types.UUID(s.CallID),
	}
}
