import { useEffect, useRef, useState, type FormEvent } from 'react'
import {
  chatSeenMarker,
  useCallActions,
  useCallSnapshot,
  useCallUi,
  type CallChatMessageView,
} from '@/features/call/model'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { EmptyState, Icon, IconButton, Tag, TextField } from '@/shared/ui'
import styles from './CallChat.module.css'

/** Длина сообщения чата звонка, символов (PROTOCOL.md §9, как у сообщений чатов). */
export const CALL_CHAT_MAX_LENGTH = 1000

const timeFormat = new Intl.DateTimeFormat('ru-RU', { hour: '2-digit', minute: '2-digit' })

export interface CallChatProps {
  /** Чат на экране: всё показанное считается прочитанным. */
  active: boolean
}

/**
 * Временный чат звонка (F5): предупреждение, лента, поле ввода. Новые сообщения
 * зачитываются вежливо (role="log").
 */
export function CallChat({ active }: CallChatProps) {
  const messages = useCallSnapshot((s) => s.chat.messages)
  const actions = useCallActions()
  const markChatSeen = useCallUi((s) => s.markChatSeen)
  const isMobile = useIsMobile()
  const [text, setText] = useState('')
  const listRef = useRef<HTMLDivElement>(null)
  const lastId = messages.at(-1)?.id ?? null
  const seenMarker = chatSeenMarker(messages)

  // Пока чат открыт, всё в нём прочитано
  useEffect(() => {
    if (active) markChatSeen(seenMarker)
  }, [active, seenMarker, markChatSeen])

  // Новое сообщение — прокрутка вниз
  useEffect(() => {
    const list = listRef.current
    if (list) list.scrollTop = list.scrollHeight
  }, [lastId])

  const trimmed = text.trim()
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (trimmed === '') return
    actions.sendChatMessage(trimmed.slice(0, CALL_CHAT_MAX_LENGTH))
    setText('')
  }

  return (
    <div className={styles.chat}>
      <p className={styles.notice}>
        <Icon name="info" size={16} />
        Чат не сохраняется и исчезнет после звонка
      </p>
      <div
        ref={listRef}
        role="log"
        aria-live="polite"
        aria-label="Сообщения чата звонка"
        tabIndex={0}
        className={styles.list}
      >
        {messages.length === 0 ? (
          <EmptyState
            size="panel"
            icon="chat"
            title="Сообщений пока нет"
            text="Здесь можно писать всем, кто в звонке, включая гостей"
            headingLevel="h3"
            className={styles.empty}
          />
        ) : (
          messages.map((m) => <ChatLine key={m.id} message={m} />)
        )}
      </div>
      <form className={styles.form} onSubmit={submit}>
        <TextField
          aria-label="Сообщение в чат звонка"
          placeholder="Сообщение"
          size={isMobile ? 'l' : 'm'}
          value={text}
          maxLength={CALL_CHAT_MAX_LENGTH}
          autoComplete="off"
          enterKeyHint="send"
          onChange={(event) => setText(event.target.value)}
          className={styles.field}
        />
        <IconButton
          type="submit"
          icon="send"
          label="Отправить"
          variant="primary"
          size={isMobile ? 48 : 40}
          disabled={trimmed === ''}
        />
      </form>
    </div>
  )
}

function systemText(m: CallChatMessageView): string {
  const who = m.isGuest ? `${m.name} (гость)` : m.name
  return m.event === 'left' ? `${who} больше не в звонке` : `${who} теперь в звонке`
}

function ChatLine({ message: m }: { message: CallChatMessageView }) {
  const time = timeFormat.format(new Date(m.sentAt))
  if (m.kind === 'system') {
    return <p className={styles.system}>{systemText(m)}</p>
  }
  return (
    <article className={styles.message} data-status={m.status}>
      <header className={styles.meta}>
        <span className={styles.author}>{m.isSelf ? `${m.name} (вы)` : m.name}</span>
        {m.isGuest && <Tag>Гость</Tag>}
        <time dateTime={m.sentAt} className={styles.time}>
          {time}
        </time>
      </header>
      <p className={styles.text}>{m.text}</p>
      {m.status === 'sending' && (
        <p className={styles.status}>
          <Icon name="clock" size={16} />
          Отправляется
        </p>
      )}
      {m.status === 'failed' && (
        <p className={styles.status} data-failed>
          <Icon name="warning" size={16} />
          Не отправлено
        </p>
      )}
    </article>
  )
}
