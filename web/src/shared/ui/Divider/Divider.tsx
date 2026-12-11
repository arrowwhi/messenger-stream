import { cx } from '@/shared/lib/cx'
import styles from './Divider.module.css'

export interface DividerProps {
  /** Подпись по центру: дата, «Непрочитанные сообщения». */
  label?: string
  className?: string
}

/** Горизонтальный разделитель, по желанию с подписью. */
export function Divider({ label, className }: DividerProps) {
  if (!label) return <hr className={cx(styles.line, className)} />
  return (
    <div role="separator" className={cx(styles.labelled, className)}>
      <span className={styles.label}>{label}</span>
    </div>
  )
}
