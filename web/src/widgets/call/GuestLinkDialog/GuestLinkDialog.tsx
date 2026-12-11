import { useState } from 'react'
import { useCallActions, useCallSnapshot, useCallUi } from '@/features/call/model'
import { Button, ConfirmDialog, CopyField, Modal, toast } from '@/shared/ui'
import styles from './GuestLinkDialog.module.css'
import { useMountedOpen } from '../lib/useMountedOpen'

/**
 * «Пригласить гостя» (F1): создать ссылку, скопировать, отозвать с подтверждением.
 * Десктоп — окно 480, мобильный — нижний лист. Тост об отзыве показывает useCallToasts
 * по событию guest_link_revoked.
 */
export function GuestLinkDialog() {
  const open = useMountedOpen(useCallUi((s) => s.guestLinkOpen))
  const setOpen = useCallUi((s) => s.setGuestLinkOpen)
  const link = useCallSnapshot((s) => s.guestLink)
  const busy = useCallSnapshot((s) => s.guestLinkBusy)
  const actions = useCallActions()
  const [confirming, setConfirming] = useState(false)

  const revoke = () => {
    actions.revokeGuestLink()
    setConfirming(false)
  }

  return (
    <>
      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title="Пригласить гостя"
        width={480}
        mobile="sheet"
      >
        <div className={styles.body}>
          <p className={styles.text}>
            Гость сможет говорить, слушать и видеть экран. Чат группы он не увидит. Ссылка
            перестанет работать, когда звонок закончится.
          </p>
          {link ? (
            <>
              <CopyField
                value={link.url}
                onCopied={() => toast.show({ tone: 'success', text: 'Ссылка скопирована' })}
              />
              <Button
                variant="dangerText"
                iconLeft="trash"
                loading={busy}
                className={styles.revoke}
                onClick={() => setConfirming(true)}
              >
                Отозвать ссылку
              </Button>
            </>
          ) : (
            <Button
              variant="primary"
              iconLeft="link"
              loading={busy}
              className={styles.create}
              onClick={() => actions.createGuestLink()}
            >
              Создать ссылку
            </Button>
          )}
        </div>
      </Modal>
      <ConfirmDialog
        open={open && confirming}
        title="Отозвать ссылку?"
        text="Гости, которые уже в звонке, останутся. Новые по этой ссылке не войдут."
        confirmLabel="Отозвать"
        danger
        onConfirm={revoke}
        onCancel={() => setConfirming(false)}
      />
    </>
  )
}
