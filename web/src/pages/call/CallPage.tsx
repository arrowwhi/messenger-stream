import {
  isStagePhase,
  useCallSnapshot,
  useCallUi,
  type CallJoinTarget,
} from '@/features/call/model'
import { Button } from '@/shared/ui'
import {
  CallEnded,
  CallStage,
  MicGate,
  OutgoingCallCard,
  RoomFullDialog,
  isInviteOutcome,
} from '@/widgets/call'
import styles from './CallPage.module.css'

export interface CallPageProps {
  /** Куда входим: чат группы или личного звонка. */
  target: CallJoinTarget
  /** Закрыть звонок и вернуться к переписке (итог, «Комната заполнена»). */
  onClose?: () => void
}

/**
 * Звонок участника в области переписки (слот callStage каркаса): исходящий вызов (D1),
 * разговор, итог. Свёрнутый звонок
 * (CollapsedCallBar) и входящий вызов (IncomingCallCard) ставит каркас — они видны на
 * любом экране. Пока звонок свёрнут или ещё не начат, страница рисует только окна
 * входа (E8) и «Комната заполнена» (E7). Тосты и сброс состояния — в CallHost, который
 * каркас ставит один раз на всё время звонка (страница при сворачивании перемонтируется).
 */
export function CallPage({ target, onClose }: CallPageProps) {
  const phase = useCallSnapshot((s) => s.phase)
  const endReason = useCallSnapshot((s) => s.endReason)
  const collapsed = useCallUi((s) => s.collapsed)
  const roomFullDismissed = useCallUi((s) => s.roomFullDismissed)
  const dismissRoomFull = useCallUi((s) => s.dismissRoomFull)

  const roomFull = phase === 'ended' && endReason === 'room_full'
  const closeRoomFull = () => {
    dismissRoomFull()
    onClose?.()
  }

  return (
    <>
      <MicGate target={target} />
      <RoomFullDialog open={roomFull && !roomFullDismissed} onClose={closeRoomFull} />
      {isStagePhase(phase) && !collapsed && <CallStage />}
      {phase === 'ringing' && <OutgoingCallCard />}
      {phase === 'ended' && isInviteOutcome(endReason) && <OutgoingCallCard onClose={onClose} />}
      {phase === 'ended' && !roomFull && !isInviteOutcome(endReason) && (
        <div className={styles.ended}>
          <CallEnded
            reason={endReason}
            action={
              onClose && (
                <Button variant="secondary" onClick={onClose}>
                  Вернуться к чату
                </Button>
              )
            }
          />
        </div>
      )}
    </>
  )
}
