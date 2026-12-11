import { Button } from '../Button'
import { Modal } from '../Modal'
import styles from './ConfirmDialog.module.css'

export interface ConfirmDialogProps {
  open: boolean
  title: string
  text?: string
  confirmLabel: string
  cancelLabel?: string
  /** Разрушительное действие — красная кнопка. */
  danger?: boolean
  /** Действие выполняется: спиннер на кнопке, закрыть нельзя. */
  loading?: boolean
  onConfirm: () => void
  onCancel: () => void
}

/** Подтверждение действия: окно 400 px, на мобильном — нижний лист. */
export function ConfirmDialog({
  open,
  title,
  text,
  confirmLabel,
  cancelLabel = 'Отмена',
  danger = false,
  loading = false,
  onConfirm,
  onCancel,
}: ConfirmDialogProps) {
  const cancel = () => {
    if (!loading) onCancel()
  }

  return (
    <Modal
      open={open}
      onClose={cancel}
      title={title}
      width={400}
      mobile="sheet"
      footer={
        <>
          <Button variant="secondary" onClick={cancel} disabled={loading}>
            {cancelLabel}
          </Button>
          <Button variant={danger ? 'danger' : 'primary'} loading={loading} onClick={onConfirm}>
            {confirmLabel}
          </Button>
        </>
      }
    >
      {text && <p className={styles.text}>{text}</p>}
    </Modal>
  )
}
