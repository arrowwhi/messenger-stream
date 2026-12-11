package converter

import (
	"errors"
	"net/http"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
)

// Тексты ошибок переписки для человека.
const (
	MsgForbiddenOwner      = "Это может сделать только владелец группы."
	MsgGroupOnly           = "Это можно сделать только в группе."
	MsgOwnerMustTransfer   = "Чтобы покинуть группу, сначала передайте её другому участнику."
	MsgIdempotencyConflict = "Этот client_id уже использован для другого сообщения."
	MsgMessageIsSystem     = "На системное сообщение нельзя поставить реакцию."
	MsgCursorConflict      = "Параметры before, after и around нельзя передавать вместе."
	MsgInvalidCursor       = "Некорректный курсор страницы."
)

// ChatError переводит ошибку сценариев переписки (domain/chat, usecase/chat)
// в статус и тело ошибки контракта. ok — false, если ошибка незнакомая (500).
//
// Чат, сообщение или участие, недоступные пользователю, неотличимы от
// несуществующих — 404. Ошибки полей (в том числе not_found, not_member,
// self) — 422 validation_failed с fields.
func ChatError(err error) (status int, body dto.Error, ok bool) {
	var ve *chat.ValidationError
	switch {
	case errors.As(err, &ve):
		return http.StatusUnprocessableEntity, Error(dto.ErrorCodeValidationFailed, MsgValidationFailed, fieldCodes(ve.Fields)), true
	case errors.Is(err, chat.ErrChatNotFound), errors.Is(err, chat.ErrNotMember), errors.Is(err, chat.ErrMessageNotFound):
		return http.StatusNotFound, Error(dto.ErrorCodeNotFound, MsgNotFound, nil), true
	case errors.Is(err, chatuc.ErrForbidden):
		return http.StatusForbidden, Error(dto.ErrorCodeForbidden, MsgForbiddenOwner, nil), true
	case errors.Is(err, chat.ErrGroupOnly):
		return http.StatusUnprocessableEntity, Error(dto.ErrorCodeGroupOnly, MsgGroupOnly, nil), true
	case errors.Is(err, chatuc.ErrMessageIsSystem):
		return http.StatusUnprocessableEntity, Error(dto.ErrorCodeMessageIsSystem, MsgMessageIsSystem, nil), true
	case errors.Is(err, chat.ErrOwnerMustTransfer):
		return http.StatusConflict, Error(dto.ErrorCodeOwnerMustTransfer, MsgOwnerMustTransfer, nil), true
	case errors.Is(err, chat.ErrIdempotencyConflict):
		return http.StatusConflict, Error(dto.ErrorCodeIdempotencyConflict, MsgIdempotencyConflict, nil), true
	case errors.Is(err, chatuc.ErrCursorConflict):
		return http.StatusBadRequest, Error(dto.ErrorCodeBadRequest, MsgCursorConflict, nil), true
	case errors.Is(err, chatuc.ErrInvalidCursor):
		return http.StatusBadRequest, Error(dto.ErrorCodeBadRequest, MsgInvalidCursor, nil), true
	}
	return 0, dto.Error{}, false
}

// ChatList — страница чатов глазами viewerID; next пуст — null. calls —
// сводки идущих звонков по id чата (нет в карте — call: null).
func ChatList(views []chat.View, next string, viewerID int64, calls map[int64]call.Summary) (dto.ChatList, error) {
	out := dto.ChatList{Items: make([]dto.Chat, 0, len(views)), NextCursor: pageCursorOrNull(next)}
	for _, v := range views {
		var summary *call.Summary
		if s, ok := calls[v.Chat.ID]; ok {
			summary = &s
		}
		c, err := Chat(v, summary, viewerID)
		if err != nil {
			return dto.ChatList{}, err
		}
		out.Items = append(out.Items, c)
	}
	return out, nil
}
