import { useId, type ReactNode } from 'react'
import { cx } from '@/shared/lib/cx'
import { Logo } from '../Logo'
import styles from './AuthCard.module.css'

export interface AuthCardProps {
  title: string
  children: ReactNode
  /** Строка под формой: «Уже есть аккаунт? Войти», подсказка про приглашения. */
  footer?: ReactNode
  className?: string
}

/**
 * Карточка входа: логотип, заголовок, содержимое. 400 px по центру; на мобильном —
 * без рамки, во всю ширину.
 */
export function AuthCard({ title, children, footer, className }: AuthCardProps) {
  const titleId = useId()
  return (
    <section className={cx(styles.card, className)} aria-labelledby={titleId}>
      <Logo size="l" className={styles.logo} />
      <h1 id={titleId} className={styles.title}>
        {title}
      </h1>
      <div className={styles.body}>{children}</div>
      {footer && <div className={styles.footer}>{footer}</div>}
    </section>
  )
}
