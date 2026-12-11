import { useEffect, useId, useRef } from 'react'
import {
  useIncomingCall,
  useIncomingCallActions,
  type IncomingCallView,
} from '@/features/call/model'
import { LOW_HEIGHT_QUERY } from '@/shared/config/breakpoints'
import { useMediaQuery } from '@/shared/hooks/useMediaQuery'
import { Avatar, Button } from '@/shared/ui'
import styles from './IncomingCallCard.module.css'

export interface IncomingCallCardProps {
  /** Пользователь уже в звонке — компактный тост-вызов вместо окна. */
  inCall?: boolean
}

/**
 * Входящий вызов (D2) поверх любого экрана: окно 400 с затемнением; на мобильном —
 * на весь экран, кнопки внизу; на низком экране — в две колонки. Если пользователь уже
 * в звонке — компактная карточка «Принять (текущий звонок завершится)». Рингтон — не здесь.
 */
export function IncomingCallCard({ inCall = false }: IncomingCallCardProps) {
  const call = useIncomingCall()
  const actions = useIncomingCallActions()
  if (!call || !actions) return null
  return inCall ? (
    <IncomingToast key={call.callId} call={call} {...actions} />
  ) : (
    <IncomingDialog key={call.callId} call={call} {...actions} />
  )
}

interface ViewProps {
  call: IncomingCallView
  accept: (callId: string) => void
  decline: (callId: string) => void
}

function IncomingDialog({ call, accept, decline }: ViewProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()
  const lowHeight = useMediaQuery(LOW_HEIGHT_QUERY)

  // Модальный <dialog>: фокус внутри и инертная страница под ним — от браузера
  useEffect(() => {
    const dialog = ref.current
    if (!dialog) return
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
    if (!dialog.open) dialog.showModal()
    return () => {
      if (dialog.open) dialog.close()
      previous?.focus({ preventScroll: true })
    }
  }, [])

  const declineButton = (
    <Button variant="danger" iconLeft="phoneOff" size="l" onClick={() => decline(call.callId)}>
      Отклонить
    </Button>
  )
  const acceptButton = (
    <Button
      variant="success"
      iconLeft="phone"
      size="l"
      autoFocus
      onClick={() => accept(call.callId)}
    >
      Принять
    </Button>
  )

  return (
    <dialog
      ref={ref}
      className={styles.dialog}
      aria-labelledby={titleId}
      // Esc не отклоняет вызов: решение — только кнопками
      onCancel={(event) => event.preventDefault()}
    >
      <div className={styles.card}>
        <div className={styles.who}>
          <Avatar
            name={call.from.name}
            colorKey={`u${call.from.userId}`}
            size={lowHeight ? 72 : 96}
            className={styles.avatar}
          />
          <div className={styles.whoText}>
            <h2 id={titleId} className={styles.name}>
              {call.from.name}
            </h2>
            <p className={styles.subtitle}>Входящий звонок</p>
          </div>
        </div>
        <div className={styles.actions}>
          {/* Низкий экран (две колонки): «Принять» над «Отклонить», как в макете;
              порядок в разметке — тот же, что на экране, чтобы совпадал порядок Tab */}
          {!lowHeight && declineButton}
          {acceptButton}
          {lowHeight && declineButton}
        </div>
      </div>
    </dialog>
  )
}

function IncomingToast({ call, accept, decline }: ViewProps) {
  const titleId = useId()
  return (
    <section
      role="alertdialog"
      aria-labelledby={titleId}
      aria-describedby={`${titleId}-text`}
      className={styles.toast}
    >
      <div className={styles.toastWho}>
        <Avatar name={call.from.name} colorKey={`u${call.from.userId}`} size={40} />
        <div className={styles.toastText}>
          <h2 id={titleId} className={styles.toastName}>
            {call.from.name}
          </h2>
          <p id={`${titleId}-text`} className={styles.subtitle}>
            Входящий звонок
          </p>
        </div>
      </div>
      <div className={styles.toastActions}>
        <Button variant="danger" size="s" onClick={() => decline(call.callId)}>
          Отклонить
        </Button>
        <Button variant="success" size="s" onClick={() => accept(call.callId)}>
          Принять (текущий звонок завершится)
        </Button>
      </div>
    </section>
  )
}
