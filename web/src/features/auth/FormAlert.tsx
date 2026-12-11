import type { ReactNode } from 'react'
import { Icon } from '@/shared/ui'
import styles from './FormAlert.module.css'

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
