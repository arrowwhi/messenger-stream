import type { ReactNode } from 'react'
import { cx } from '@/shared/lib/cx'
import styles from './Tag.module.css'

export interface TagProps {
  tone?: 'neutral' | 'accent'
  children: ReactNode
  className?: string
}

/** Метка: «Создатель», «Гость», «Вы». */
export function Tag({ tone = 'neutral', children, className }: TagProps) {
  return (
    <span className={cx(styles.tag, className)} data-tone={tone}>
      {children}
    </span>
  )
}
