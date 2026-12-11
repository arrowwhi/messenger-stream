import { useState } from 'react'
import type { S } from '@/api'
import { Button, CopyField, Modal, toast } from '@/shared/ui'
import { inviteLink } from './inviteLink'
import styles from './Invites.module.css'

export interface CreateInviteDialogProps {
  /** Созданный инвайт; null — окно закрыто. */
  invite: S['Invite'] | null
  onClose: () => void
}

/** C2 «Приглашение создано»: ссылка с копированием. Окно 400, на мобильном — нижний лист. */
export function CreateInviteDialog({ invite, onClose }: CreateInviteDialogProps) {
  return (
    <Modal
      open={invite !== null}
      onClose={onClose}
      title="Приглашение создано"
      width={400}
      mobile="sheet"
      footer={<Button onClick={onClose}>Готово</Button>}
    >
      {invite && <InviteLinkBody key={invite.id} code={invite.code} />}
    </Modal>
  )
}

function InviteLinkBody({ code }: { code: string }) {
  const [manual, setManual] = useState(false)
  return (
    <div className={styles.dialogBody}>
      <CopyField
        label="Ссылка-приглашение"
        value={inviteLink(code)}
        onCopied={() => {
          setManual(false)
          toast.show({ tone: 'success', text: 'Ссылка скопирована' })
        }}
        onCopyFailed={() => setManual(true)}
      />
      {manual && (
        <p className={styles.manual} role="status">
          Скопируйте ссылку вручную
        </p>
      )}
      <p className={styles.note}>Ссылка одноразовая: сработает для одного человека</p>
    </div>
  )
}
