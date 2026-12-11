import type { ReactNode } from 'react'
import { cx } from '@/shared/lib/cx'
import { Icon } from '../Icon'
import styles from './PageError.module.css'

export interface PageErrorProps {
  title: string
  text?: string
  /** «Повторить» или «На главную». */
  action?: ReactNode
  className?: string
}

/** Состояние ошибки страницы: занимает всю доступную область и центрируется. */
export function PageError({ title, text, action, className }: PageErrorProps) {
  return (
    <section className={cx(styles.root, className)} aria-labelledby="page-error-title">
      <span className={styles.icon}>
        <Icon name="warning" size={24} />
      </span>
      <h1 id="page-error-title" className={styles.title}>
        {title}
      </h1>
      {text && <p className={styles.text}>{text}</p>}
      {action && <div className={styles.action}>{action}</div>}
    </section>
  )
}
