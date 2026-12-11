package handler

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/domain/chat"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/converter"
	"github.com/arrowwhi/messenger-stream/internal/transport/http/dto"
	chatuc "github.com/arrowwhi/messenger-stream/internal/usecase/chat"
)

// ListMessages — GET /api/chats/{chat_id}/messages. Пределы параметров (before
// ≥ 1, after и around ≥ 0, limit 1–100) проверяются здесь: strict-сервер схему
// не проверяет. Несколько курсоров сразу — 400 (это проверяет сценарий).
func (h *Chats) ListMessages(ctx context.Context, req dto.ListMessagesRequestObject) (dto.ListMessagesResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := positiveIDs(req.ChatId); err != nil {
		return nil, err
	}
	p := req.Params
	q := chat.HistoryQuery{Before: p.Before, After: p.After, Around: p.Around}
	switch {
	case p.Before != nil && *p.Before < 1:
		return nil, BadRequest("Параметр before должен быть не меньше 1.")
	case p.After != nil && *p.After < 0, p.Around != nil && *p.Around < 0:
		return nil, BadRequest("Параметры after и around не могут быть отрицательными.")
	}
	if p.Limit != nil {
		if *p.Limit < 1 || *p.Limit > chat.HistoryMaxLimit {
			return nil, BadRequest("Параметр limit должен быть от 1 до 100.")
		}
		q.Limit = *p.Limit
	}
	page, err := h.svc.History(ctx, me, req.ChatId, q)
	if err != nil {
		return nil, err
	}
	items, err := converter.Messages(page.Items, me)
	if err != nil {
		return nil, err
	}
	return dto.ListMessages200JSONResponse{
		Items: items, HasMoreBefore: page.HasMoreBefore, HasMoreAfter: page.HasMoreAfter,
	}, nil
}

// SendMessage — POST /api/chats/{chat_id}/messages: 201 — создано, 200 —
// повтор с тем же client_id.
func (h *Chats) SendMessage(ctx context.Context, req dto.SendMessageRequestObject) (dto.SendMessageResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, errNoBody
	}
	in := chatuc.SendInput{ChatID: req.ChatId, Text: req.Body.Text, ClientID: chat.ClientID(req.Body.ClientId)}
	if req.Body.ReplyToId != nil {
		in.ReplyToID = *req.Body.ReplyToId
		if err := positiveIDs(in.ReplyToID); err != nil {
			return nil, err
		}
	}
	if err := positiveIDs(req.ChatId); err != nil {
		return nil, err
	}
	msg, created, err := h.svc.Send(ctx, me, in)
	if err != nil {
		return nil, err
	}
	out, err := converter.Message(msg, me)
	if err != nil {
		return nil, err
	}
	if created {
		return dto.SendMessage201JSONResponse(out), nil
	}
	return dto.SendMessage200JSONResponse(out), nil
}

// MarkRead — POST /api/chats/{chat_id}/read: 204 и при меньшем значении.
func (h *Chats) MarkRead(ctx context.Context, req dto.MarkReadRequestObject) (dto.MarkReadResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, errNoBody
	}
	if err := positiveIDs(req.ChatId, req.Body.MessageId); err != nil {
		return nil, err
	}
	if err := h.svc.MarkRead(ctx, me, req.ChatId, req.Body.MessageId); err != nil {
		return nil, err
	}
	return dto.MarkRead204Response{}, nil
}

// SetReaction — PUT /api/messages/{message_id}/reaction.
func (h *Chats) SetReaction(ctx context.Context, req dto.SetReactionRequestObject) (dto.SetReactionResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, errNoBody
	}
	if err := positiveIDs(req.MessageId); err != nil {
		return nil, err
	}
	res, err := h.svc.SetReaction(ctx, me, req.MessageId, chat.Emoji(req.Body.Emoji))
	if err != nil {
		return nil, err
	}
	return dto.SetReaction200JSONResponse(converter.MessageReactions(res.ChatID, res.MessageID, res.Reactions, me)), nil
}

// RemoveReaction — DELETE /api/messages/{message_id}/reaction, идемпотентно.
func (h *Chats) RemoveReaction(ctx context.Context, req dto.RemoveReactionRequestObject) (dto.RemoveReactionResponseObject, error) {
	me, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if err := positiveIDs(req.MessageId); err != nil {
		return nil, err
	}
	res, err := h.svc.RemoveReaction(ctx, me, req.MessageId)
	if err != nil {
		return nil, err
	}
	return dto.RemoveReaction200JSONResponse(converter.MessageReactions(res.ChatID, res.MessageID, res.Reactions, me)), nil
}
