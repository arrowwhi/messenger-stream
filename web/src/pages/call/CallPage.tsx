import { useState } from 'react'
import {
  isStagePhase,
  useCallSnapshot,
  useCallUi,
  type CallJoinTarget,
} from '@/features/call/model'
import { Button } from '@/shared/ui'
import { CallEnded, CallStage, MicGate, RoomFullDialog, useCallToasts } from '@/widgets/call'
import styles from './CallPage.module.css'
import { useResetUiOnNewCall } from './useResetUiOnNewCall'

export interface CallPageProps {
  /** Куда входим: чат группы или личного звонка. */
  target: CallJoinTarget
  /** Закрыть звонок и вернуться к переписке (итог, «Комната заполнена»). */
  onClose?: () => void
}

/**
 * Звонок участника в области переписки (слот callStage каркаса). Свёрнутый звонок
 * (CollapsedCallBar) и входящий вызов (IncomingCallCard) ставит каркас — они видны на
 * любом экране. Пока звонок свёрнут или ещё не начат, страница рисует только окна
 * входа (E8) и «Комната заполнена» (E7).
 */
export function CallPage({ target, onClose }: CallPageProps) {
  useCallToasts()
  useResetUiOnNewCall()
  const phase = useCallSnapshot((s) => s.phase)
  const endReason = useCallSnapshot((s) => s.endReason)
  const callId = useCallSnapshot((s) => s.callId)
  const collapsed = useCallUi((s) => s.collapsed)
  const [dismissedRoomFull, setDismissedRoomFull] = useState<string | null>(null)

  const roomFull = phase === 'ended' && endReason === 'room_full'
  const closeRoomFull = () => {
    setDismissedRoomFull(callId ?? '')
    onClose?.()
  }

  return (
    <>
      <MicGate target={target} />
      <RoomFullDialog
        open={roomFull && dismissedRoomFull !== (callId ?? '')}
        onClose={closeRoomFull}
      />
      {isStagePhase(phase) && !collapsed && <CallStage />}
      {phase === 'ended' && !roomFull && (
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
