package call

import (
	"context"

	"github.com/arrowwhi/messenger-stream/internal/domain/call"
)

// Личный вызов в сигнализации (api/PROTOCOL.md §4). Операции идут по общему
// шаблону: чтения из базы — до mu (Service.prepare*), операция над
// хранилищем и постановка кадров — под mu (enter, apply), сводки и записи в
// чат — после (settle). Кому что слать — в publishFrames (RingStarted,
// CallAccepted, CallEnded с Missed); таймаут вызова — в Sweep.

// Invite — call.invite: личный вызов собеседника. Звонящему соединению —
// call.state (ringing), вызываемому — call.ring на все соединения; сводки
// call.summary нет. Если звонящий был в другом звонке, он из него выходит
// (события той комнаты — первыми). Вызываемый занят другим вызовом —
// звонящему сразу call.ended {busy} без call.state, вызываемому ничего, в чат
// — call_missed {busy}. Возвращает call_id для ack (и при busy вызываемого).
// Ошибки: call.ErrBusy (занят сам звонящий или чат), call.ErrNotDirect,
// ошибки чтения чата и участия.
func (s *Signaling) Invite(ctx context.Context, req InviteRequest) (call.ID, error) {
	in, err := s.calls.prepareInvite(ctx, req)
	if err != nil {
		return call.ID{}, err
	}
	if _, err := s.enter(ctx, req.Conn, false, func() (call.JoinResult, error) {
		return s.calls.invitePrepared(in)
	}); err != nil {
		return call.ID{}, err
	}
	return in.NewCallID, nil
}

// Accept — call.accept: первая вкладка вызываемого выигрывает. Ей —
// call.state (active), звонящему — call.peer.joined и новый call.state,
// остальным вкладкам вызываемого — call.ended {answered_elsewhere},
// участникам чата — call.summary. Если вызываемый был в другом звонке, он из
// него выходит (события той комнаты — первыми). Вызов уже принят или
// закончился — call.ErrCallEnded; принимает не вызываемый —
// call.ErrNotCallee.
func (s *Signaling) Accept(ctx context.Context, req AcceptRequest) error {
	p, err := s.calls.prepareAccept(ctx, req)
	if err != nil {
		return err
	}
	_, err = s.enter(ctx, req.Conn, false, func() (call.JoinResult, error) {
		return s.calls.acceptPrepared(req.CallID, p)
	})
	return err
}

// Decline — call.decline вызываемым: звонящему call.ended {declined},
// другим вкладкам вызываемого — {declined_elsewhere}, отклонившей — только
// ack; в чат — call_missed {declined}.
func (s *Signaling) Decline(ctx context.Context, conn call.ConnID, userID int64, callID call.ID) error {
	return s.apply(ctx, func() (call.Result, error) { return s.calls.Decline(ctx, conn, userID, callID) })
}

// Cancel — call.cancel звонящим: обоим call.ended {cancelled}, в чат —
// call_missed {cancelled}.
func (s *Signaling) Cancel(ctx context.Context, userID int64, callID call.ID) error {
	return s.apply(ctx, func() (call.Result, error) { return s.calls.Cancel(ctx, userID, callID) })
}
