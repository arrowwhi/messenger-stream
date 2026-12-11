import type { ReactNode } from 'react'
import { Icon } from '@/shared/ui'
import styles from './FormAlert.module.css'
import { AUTH_TEXT } from './messages'

export interface FormAlertProps {
  children: ReactNode
  /** Иконка: нет сети или предупреждение. */
  icon?: 'warning' | 'offline'
}

/** Ошибка формы целиком (не конкретного поля): баннер над кнопкой, читается диктором сразу. */
export function FormAlert({ children, icon = 'warning' }: FormAlertProps) {
  return (
    <div className={styles.alert} role="alert">
      <Icon name={icon} size={20} className={styles.icon} />
      <p className={styles.text}>{children}</p>
    </div>
  )
}

export interface RateLimitAlertProps {
  /** Сколько осталось, с; обновляется каждую секунду. */
  secondsLeft: number
  /** Пауза целиком, с: её читает диктор, чтобы не объявлять каждую секунду отсчёта. */
  total: number
}

/** «Слишком много попыток. Попробуйте через N» с живым отсчётом. */
export function RateLimitAlert({ secondsLeft, total }: RateLimitAlertProps) {
  return (
    <FormAlert>
      <span aria-hidden="true">{AUTH_TEXT.rateLimited(secondsLeft)}</span>
      <span className="visually-hidden">{AUTH_TEXT.rateLimited(total)}</span>
    </FormAlert>
  )
}
