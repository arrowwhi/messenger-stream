import type { ReactNode } from 'react'
import { cx } from '@/shared/lib/cx'
import { useModalDialog } from '../Modal/useModalDialog'
import styles from './BottomSheet.module.css'

export interface BottomSheetProps {
  open: boolean
  onClose: () => void
  /** Подпись листа для экранного диктора. */
  label: string
  /** Видимый заголовок над содержимым (необязательно). */
  title?: string
  children?: ReactNode
  className?: string
}

/**
 * Нижний лист с ручкой (DESIGN.md §2.4, «Общие правила мобильной раскладки») на
 * нативном <dialog>: ловушка фокуса, Esc и клик по затемнению закрывают, фокус
 * возвращается туда, где был. В отличие от `Modal mobile="sheet"`, остаётся нижним
 * листом на любой ширине — для сенсорных экранов без наведения (планшет тоже).
 */
export function BottomSheet({
  open,
  onClose,
  label,
  title,
  children,
  className,
}: BottomSheetProps) {
  const dialog = useModalDialog(open, onClose)
  return (
    <dialog {...dialog} className={cx(styles.sheet, className)} aria-label={label}>
      {open && (
        <>
          <span className={styles.handle} aria-hidden="true" />
          {title && <h2 className={styles.title}>{title}</h2>}
          {children}
        </>
      )}
    </dialog>
  )
}
