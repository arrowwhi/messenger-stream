import { isStagePhase, useCallSnapshot } from '@/features/call/model'
import { CallEnded, CallHost, CallStage, MicGate } from '@/widgets/call'
import styles from './CallPage.module.css'

const GUEST_TARGET = { guest: true } as const

/**
 * Звонок глазами гостя (F4–F6): на всю ширину, без списка чатов; панель управления без
 * показа экрана и гостевой ссылки (их скрывает снимок: self.isGuest, canShareScreen).
 * Вход гостя (F2–F3), итог и «Назад» с проверки микрофона — в pages/guest (модель
 * features/guest); там же создаётся контроллер гостя.
 */
export function GuestCallPage() {
  const phase = useCallSnapshot((s) => s.phase)
  const endReason = useCallSnapshot((s) => s.endReason)

  return (
    <div className={styles.guest}>
      {/* У гостя нет каркаса: страница и есть всё время звонка */}
      <CallHost />
      <MicGate target={GUEST_TARGET} cancelLabel="Назад" />
      {isStagePhase(phase) && <CallStage />}
      {phase === 'ended' && <CallEnded reason={endReason} guest />}
    </div>
  )
}
