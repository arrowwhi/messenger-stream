import type { ReactNode } from 'react'
import { cx } from '@/shared/lib/cx'
import { Icon, type IconName } from '../Icon'
import styles from './EmptyState.module.css'

export interface EmptyStateProps {
  icon: IconName
  title: string
  text?: string
  /** Кнопка или ряд кнопок (необязательно). */
  action?: ReactNode
  /** page — на весь экран или область переписки; panel — в списке, панели, окне. */
  size?: 'page' | 'panel'
  /** Уровень заголовка: на странице-заглушке это h1. */
  headingLevel?: 'h1' | 'h2' | 'h3'
  className?: string
}

/** Пустое состояние: иконка в круге, заголовок, строка текста, действие. */
export function EmptyState({
  icon,
  title,
  text,
  action,
  size = 'page',
  headingLevel: Heading = 'h2',
  className,
}: EmptyStateProps) {
  return (
    <div className={cx(styles.root, className)} data-size={size}>
      <span className={styles.icon}>
        <Icon name={icon} size={size === 'page' ? 24 : 20} />
      </span>
      <Heading className={styles.title}>{title}</Heading>
      {text && <p className={styles.text}>{text}</p>}
      {action && <div className={styles.action}>{action}</div>}
    </div>
  )
}
