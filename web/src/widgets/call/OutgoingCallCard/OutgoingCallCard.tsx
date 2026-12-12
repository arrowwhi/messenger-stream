import { chatColorKey, useChat } from '@/entities/chat'
import { useCallActions, useCallSnapshot } from '@/features/call/model'
import { Avatar, Button, IconButton } from '@/shared/ui'
import { endText } from '../CallEnded'
import styles from './OutgoingCallCard.module.css'

export interface OutgoingCallCardProps {
  /** Закрыть итог вызова и вернуться к переписке. */
  onClose?: () => void
}

/**
 * Исходящий личный вызов (D1) в области переписки: аватар 96 с пульсирующим кольцом,
 * имя, «Вызов…», микрофон и «Отменить». Итог («Нет ответа», «Звонок отклонён»,
 * «Абонент занят») — с «Позвонить ещё раз» и «Закрыть». На мобильном — на весь экран
 * (область переписки и так занимает экран).
 */
export function OutgoingCallCard({ onClose }: OutgoingCallCardProps) {
  const phase = useCallSnapshot((s) => s.phase)
  const endReason = useCallSnapshot((s) => s.endReason)
  const title = useCallSnapshot((s) => s.title) ?? 'Собеседник'
  const chatId = useCallSnapshot((s) => s.chatId)
  const micStatus = useCallSnapshot((s) => s.mic.status)
  const actions = useCallActions()
  // Цвет аватара — как у чата в списке и шапке (цвет собеседника)
  const chat = useChat(chatId)
  const colorKey = chat ? chatColorKey(chat) : `c${chatId ?? 0}`

  const ringing = phase === 'ringing'
  const micUsable = micStatus === 'on' || micStatus === 'muted'
  const micOn = micStatus === 'on'
  const outcome = !ringing ? endText(endReason, false).title : null

  return (
    <section className={styles.root} aria-labelledby="outgoing-call-name">
      <div className={styles.card} data-ringing={ringing || undefined}>
        <div className={styles.avatarWrap}>
          <Avatar name={title} colorKey={colorKey} size={96} />
        </div>
        <h2 id="outgoing-call-name" className={styles.name}>
          {title}
        </h2>
        <p className={styles.status} role="status">
          {ringing ? 'Вызов…' : outcome}
        </p>
        <div className={styles.actions}>
          {ringing ? (
            <>
              <IconButton
                icon={micOn ? 'mic' : 'micOff'}
                label="Микрофон"
                size={48}
                variant="secondary"
                aria-pressed={micOn}
                disabled={!micUsable}
                onClick={() => actions.toggleMic()}
              />
              <Button variant="danger" iconLeft="phoneOff" onClick={() => actions.cancelInvite()}>
                Отменить
              </Button>
            </>
          ) : (
            <>
              <Button variant="secondary" onClick={onClose}>
                Закрыть
              </Button>
              <Button
                variant="success"
                iconLeft="phone"
                disabled={chatId === null}
                onClick={() => chatId !== null && actions.invite(chatId)}
              >
                Позвонить ещё раз
              </Button>
            </>
          )}
        </div>
      </div>
    </section>
  )
}
