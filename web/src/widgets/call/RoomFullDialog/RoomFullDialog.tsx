import { Button, Modal } from '@/shared/ui'
import styles from './RoomFullDialog.module.css'
import { useMountedOpen } from '../lib/useMountedOpen'

export interface RoomFullDialogProps {
  open: boolean
  onClose: () => void
}

/** «Комната заполнена» (E7): окно 400, на мобильном — нижний лист. */
export function RoomFullDialog({ open, onClose }: RoomFullDialogProps) {
  const shown = useMountedOpen(open)
  return (
    <Modal
      open={shown}
      onClose={onClose}
      title="Комната заполнена"
      width={400}
      mobile="sheet"
      footer={
        <Button variant="primary" onClick={onClose}>
          Понятно
        </Button>
      }
    >
      <p className={styles.text}>В звонке уже 5 человек — это максимум. Попробуйте позже.</p>
    </Modal>
  )
}
