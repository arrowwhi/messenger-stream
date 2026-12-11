import { useId, type ReactNode } from 'react'
import { cx } from '@/shared/lib/cx'
import { IconButton } from '../IconButton'
import { useModalDialog } from './useModalDialog'
import styles from './Modal.module.css'

export interface ModalProps {
  open: boolean
  onClose: () => void
  title: string
  width?: 400 | 480
  /**
   * Вид на экране < 768 px: sheet — нижний лист с ручкой (подтверждения, короткие
   * формы), page — полноэкранная страница с кнопкой «назад» (списки, формы с клавиатурой).
   */
  mobile?: 'sheet' | 'page'
  /** Ряд кнопок; закреплён внизу, содержимое прокручивается. */
  footer?: ReactNode
  /** Действие в шапке справа (например, «Создать» на мобильной странице). */
  headerAction?: ReactNode
  children?: ReactNode
  className?: string
}

/** Модальное окно на нативном <dialog> (DESIGN.md §2.4). */
export function Modal({
  open,
  onClose,
  title,
  width = 480,
  mobile = 'sheet',
  footer,
  headerAction,
  children,
  className,
}: ModalProps) {
  const titleId = useId()
  const dialog = useModalDialog(open, onClose)

  return (
    <dialog
      {...dialog}
      className={cx(styles.modal, className)}
      data-width={width}
      data-mobile={mobile}
      aria-labelledby={titleId}
    >
      {open && (
        <>
          {mobile === 'sheet' && <span className={styles.handle} aria-hidden="true" />}
          <header className={styles.header}>
            <IconButton icon="arrowLeft" label="Назад" className={styles.back} onClick={onClose} />
            <h2 id={titleId} className={styles.title}>
              {title}
            </h2>
            {headerAction}
            <IconButton icon="close" label="Закрыть" className={styles.close} onClick={onClose} />
          </header>
          <div className={styles.body}>{children}</div>
          {footer && <footer className={styles.footer}>{footer}</footer>}
        </>
      )}
    </dialog>
  )
}
