import { memo } from 'react'
import { userColorKey } from '@/entities/user'
import { formatMessageTime, type DeliveryStatus, type FeedMessage } from '@/entities/message'
import { READ_ID_ATTR } from '@/features/read-tracking'
import { Avatar, Icon } from '@/shared/ui'
import { useAuthorName } from '../lib/useAuthorName'
import styles from './MessageBubble.module.css'

export interface MessageBubbleProps {
  message: FeedMessage
  /** Первое в серии: имя автора (чужое, в группе). */
  first: boolean
  /** Последнее в серии: хвост и аватар. */
  last: boolean
  /** Группа: у чужих имя и аватар. */
  group: boolean
  onRetry?: (clientId: string) => void
}

const STATUS_LABEL: Record<DeliveryStatus, string> = {
  sending: 'Отправляется',
  sent: 'Отправлено',
  read: 'Прочитано',
  failed: 'Не отправлено',
}

function DeliveryMark({ status }: { status: DeliveryStatus }) {
  const icon =
    status === 'sending'
      ? 'clock'
      : status === 'sent'
        ? 'check'
        : status === 'read'
          ? 'checkDouble'
          : 'warning'
  return (
    <span className={styles.mark} data-status={status}>
      <Icon name={icon} size={16} label={STATUS_LABEL[status]} />
    </span>
  )
}

function AuthorName({ userId }: { userId: number }) {
  return <span className={styles.author}>{useAuthorName(userId)}</span>
}

function ReplyQuote({ reply }: { reply: NonNullable<FeedMessage['replyTo']> }) {
  const name = useAuthorName(reply.author_id)
  return (
    <div className={styles.quote}>
      <span className={styles.quoteName}>{name}</span>
      <span className={styles.quoteText}>{reply.text}</span>
    </div>
  )
}

function Reactions({ reactions }: { reactions: FeedMessage['reactions'] }) {
  return (
    <ul className={styles.reactions} aria-label="Реакции">
      {reactions.map((r) => (
        <li
          key={r.emoji}
          className={styles.chip}
          data-mine={r.mine || undefined}
          aria-label={`${r.emoji} ${r.count}${r.mine ? ', есть ваша' : ''}`}
        >
          <span aria-hidden="true">{r.emoji}</span>
          <span className={styles.chipCount} aria-hidden="true">
            {r.count}
          </span>
        </li>
      ))}
    </ul>
  )
}

function SideAvatar({ userId }: { userId: number }) {
  return <Avatar name={useAuthorName(userId)} colorKey={userColorKey(userId)} size={32} />
}

/** Пузырь сообщения (DESIGN.md §2.2): своё / чужое, серии, цитата, реакции, статус. */
function MessageBubbleImpl({ message, first, last, group, onRetry }: MessageBubbleProps) {
  const { own, status } = message
  const showAvatar = group && !own
  const readAttr = !own && message.id !== null ? { [READ_ID_ATTR]: String(message.id) } : undefined

  return (
    <div
      className={styles.row}
      data-own={own || undefined}
      data-first={first || undefined}
      data-last={last || undefined}
      data-mid={message.id ?? undefined}
      {...readAttr}
    >
      {showAvatar && (
        <div className={styles.avatarSlot}>{last && <SideAvatar userId={message.authorId} />}</div>
      )}
      <div className={styles.column}>
        <div className={styles.bubble} data-tail={last || undefined}>
          {group && !own && first && <AuthorName userId={message.authorId} />}
          {message.replyTo && <ReplyQuote reply={message.replyTo} />}
          <p className={styles.text}>
            {message.text}
            <span className={styles.meta}>
              <time className={styles.time} dateTime={message.createdAt}>
                {formatMessageTime(message.createdAt)}
              </time>
              {status && <DeliveryMark status={status} />}
            </span>
          </p>
        </div>
        {message.reactions.length > 0 && <Reactions reactions={message.reactions} />}
        {status === 'failed' && message.clientId && (
          <div className={styles.failed} title={message.error}>
            <Icon name="warning" size={16} />
            <span>Не отправлено.</span>
            <button
              type="button"
              className={styles.retry}
              onClick={() => onRetry?.(message.clientId!)}
            >
              Повторить
            </button>
          </div>
        )}
      </div>
    </div>
  )
}

function sameMessage(a: FeedMessage, b: FeedMessage): boolean {
  return (
    a.key === b.key &&
    a.id === b.id &&
    a.text === b.text &&
    a.status === b.status &&
    a.reactions === b.reactions &&
    a.replyTo === b.replyTo &&
    a.createdAt === b.createdAt &&
    a.error === b.error
  )
}

/** Строки ленты пересобираются при каждом изменении окна — пузырь перерисовывается, только если изменился он сам. */
export const MessageBubble = memo(
  MessageBubbleImpl,
  (a, b) =>
    a.first === b.first &&
    a.last === b.last &&
    a.group === b.group &&
    a.onRetry === b.onRetry &&
    sameMessage(a.message, b.message),
)
