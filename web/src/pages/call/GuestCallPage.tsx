import { isStagePhase, useCallSnapshot } from '@/features/call/model'
import { CallEnded, CallStage, MicGate, useCallToasts } from '@/widgets/call'
import styles from './CallPage.module.css'
import { useResetUiOnNewCall } from './useResetUiOnNewCall'

const GUEST_TARGET = { guest: true } as const

/**
 * Звонок глазами гостя (F4–F6): на всю ширину, без списка чатов; панель управления без
 * показа экрана и гостевой ссылки (их скрывает снимок: self.isGuest, canShareScreen).
 * Вход гостя (F2–F3) — вне этой страницы.
 */
export function GuestCallPage() {
  useCallToasts()
  useResetUiOnNewCall()
  const phase = useCallSnapshot((s) => s.phase)
  const endReason = useCallSnapshot((s) => s.endReason)

  return (
    <div className={styles.guest}>
      <MicGate target={GUEST_TARGET} />
      {isStagePhase(phase) && <CallStage />}
      {phase === 'ended' && <CallEnded reason={endReason} guest />}
    </div>
  )
}
