import type { ReactNode } from 'react'
import type { CallEndReason } from '@/features/call/model'
import { EmptyState } from '@/shared/ui'
import { endText } from './endText'
import styles from './CallEnded.module.css'

export interface CallEndedProps {
  reason: CallEndReason | null
  /** Гость (F6) — страница «Звонок завершён · Спасибо, что заглянули». */
  guest?: boolean
  /** Действие под текстом, например «Вернуться к чату». */
  action?: ReactNode
}

/** Итог звонка: страница F6 для гостя, экран итога для участника. */
export function CallEnded({ reason, guest = false, action }: CallEndedProps) {
  const { title, text } = endText(reason, guest)
  return (
    <div className={styles.root} role="status">
      <EmptyState
        icon={reason === 'replaced' ? 'monitor' : 'phoneOff'}
        title={title}
        text={text}
        action={action}
        headingLevel={guest ? 'h1' : 'h2'}
      />
    </div>
  )
}
