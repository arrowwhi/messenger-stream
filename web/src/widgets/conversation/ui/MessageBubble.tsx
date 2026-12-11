import { memo, useRef, useState, type MouseEvent } from 'react'
import { userColorKey } from '@/entities/user'
import {
  formatMessageTime,
  isMine,
  myReaction,
  reactionChipLabel,
  type DeliveryStatus,
  type Emoji,
  type FeedMessage,
} from '@/entities/message'
import { READ_ID_ATTR } from '@/features/read-tracking'
import { Avatar, Icon, IconButton, Popover, type PopoverCloseReason } from '@/shared/ui'
import { useAuthorName } from '../lib/useAuthorName'
import { useLongPress } from '../lib/useLongPress'
import { ReactionPicker } from './ReactionPicker'
import { ReactorsList } from './ReactorsList'
import styles from './MessageBubble.module.css'

/** Действия над сообщением; ссылки стабильные (лента создаёт их один раз). */
export interface MessageActions {
  onRetry: (clientId: string) => void
  onReply: (message: FeedMessage) => void
  onReact: (message: FeedMessage, emoji: Emoji) => void
  onQuote: (messageId: number) => void
  /** Сенсорный экран: лист действий по долгому нажатию. */
  onOpenSheet: (message: FeedMessage) => void
  /** Сенсорный экран: лист «кто поставил». */
  onOpenReactors: (message: FeedMessage, emoji: Emoji) => void
}

export interface MessageBubbleProps {
  message: FeedMessage
  /** Первое в серии: имя автора (чужое, в группе). */
  first: boolean
  /** Последнее в серии: хвост и аватар. */
  last: boolean
  /** Группа: у чужих имя и аватар. */
  group: boolean
  meId: number
  /** Нет наведения (`hover: none`): действия — долгим нажатием, списки — листом. */
  touch: boolean
  /** Подсветка после перехода по цитате. */
  highlighted: boolean
  actions: MessageActions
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

function ReplyQuote({
  reply,
  onQuote,
}: {
  reply: NonNullable<FeedMessage['replyTo']>
  onQuote: (messageId: number) => void
}) {
  const name = useAuthorName(reply.author_id)
  return (
    <button
      type="button"
      className={styles.quote}
      aria-label={`Ответ на сообщение ${name}: ${reply.text}. Перейти к сообщению`}
      onClick={() => onQuote(reply.id)}
    >
      <span className={styles.quoteName}>{name}</span>
      <span className={styles.quoteText}>{reply.text}</span>
    </button>
  )
}

interface ReactionsProps {
  message: FeedMessage
  meId: number
  touch: boolean
  onOpenReactors: MessageActions['onOpenReactors']
}

/** Чипы реакций; нажатие показывает, кто поставил (поповер, на сенсорных — лист). */
function Reactions({ message, meId, touch, onOpenReactors }: ReactionsProps) {
  const [open, setOpen] = useState<Emoji | null>(null)
  const anchor = useRef<HTMLButtonElement | null>(null)
  const reaction = message.reactions.find((r) => r.emoji === open)
  // Реакцию сняли, пока поповер открыт, — сбросить состояние, а не только скрыть поповер:
  // иначе он откроется сам, когда кто-то снова поставит эту эмодзи.
  if (open !== null && reaction === undefined) setOpen(null)

  const onChip = (event: MouseEvent<HTMLButtonElement>, emoji: Emoji) => {
    if (touch) {
      onOpenReactors(message, emoji)
      return
    }
    anchor.current = event.currentTarget
    setOpen((current) => (current === emoji ? null : emoji))
  }

  const close = (reason: PopoverCloseReason) => {
    setOpen(null)
    if (reason === 'escape') anchor.current?.focus()
  }

  return (
    <>
      <ul className={styles.reactions} aria-label="Реакции">
        {message.reactions.map((r) => (
          <li key={r.emoji}>
            <button
              type="button"
              className={styles.chip}
              data-mine={isMine(r, meId) || undefined}
              aria-label={reactionChipLabel(r, meId)}
              aria-haspopup="dialog"
              aria-expanded={open === r.emoji}
              onClick={(event) => onChip(event, r.emoji)}
            >
              <span aria-hidden="true">{r.emoji}</span>
              <span className={styles.chipCount} aria-hidden="true">
                {r.count}
              </span>
            </button>
          </li>
        ))}
      </ul>
      {!touch && (
        <Popover
          anchorRef={anchor}
          open={reaction !== undefined}
          onClose={close}
          placement="bottom-start"
          role="dialog"
          aria-label="Кто поставил реакцию"
        >
          {reaction && <ReactorsList reaction={reaction} meId={meId} />}
        </Popover>
      )}
    </>
  )
}

function SideAvatar({ userId }: { userId: number }) {
  return <Avatar name={useAuthorName(userId)} colorKey={userColorKey(userId)} size={32} />
}

/** Кнопки «Ответить» и «Реакция» у сообщения: по наведению и фокусу (десктоп). */
function HoverActions({
  message,
  meId,
  actions,
  onPickerChange,
}: {
  message: FeedMessage
  meId: number
  actions: MessageActions
  onPickerChange: (open: boolean) => void
}) {
  const [open, setOpen] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)

  const toggle = (next: boolean) => {
    setOpen(next)
    onPickerChange(next)
  }

  const close = (reason: PopoverCloseReason | 'done') => {
    toggle(false)
    if (reason !== 'outside') trigger.current?.focus()
  }

  return (
    <>
      <div className={styles.actions}>
        <IconButton
          icon="reply"
          label="Ответить"
          size={32}
          onClick={() => actions.onReply(message)}
        />
        <IconButton
          ref={trigger}
          icon="smile"
          label="Реакция"
          size={32}
          aria-haspopup="dialog"
          aria-expanded={open}
          onClick={() => toggle(!open)}
        />
      </div>
      <Popover
        anchorRef={trigger}
        open={open}
        onClose={close}
        placement={message.own ? 'top-end' : 'top-start'}
        role="dialog"
        aria-label="Реакции и действия"
        className={styles.pickerPopover}
      >
        <ReactionPicker
          variant="popover"
          autoFocus
          selected={myReaction(message.reactions, meId)}
          onPick={(emoji) => {
            close('done')
            actions.onReact(message, emoji)
          }}
          onReply={() => {
            toggle(false)
            actions.onReply(message)
          }}
        />
      </Popover>
    </>
  )
}

/** Пузырь сообщения (DESIGN.md §2.2): своё / чужое, серии, цитата, реакции, статус, действия. */
function MessageBubbleImpl({
  message,
  first,
  last,
  group,
  meId,
  touch,
  highlighted,
  actions,
}: MessageBubbleProps) {
  const { own, status } = message
  const showAvatar = group && !own
  const readAttr = !own && message.id !== null ? { [READ_ID_ATTR]: String(message.id) } : undefined
  // Действия — только у сообщений, которые уже есть на сервере.
  const actionable = message.id !== null
  const [pickerOpen, setPickerOpen] = useState(false)
  const longPress = useLongPress(() => actions.onOpenSheet(message), touch && actionable)

  return (
    <div
      className={styles.row}
      data-own={own || undefined}
      data-first={first || undefined}
      data-last={last || undefined}
      data-mid={message.id ?? undefined}
      data-highlight={highlighted || undefined}
      data-picker={pickerOpen || undefined}
      {...readAttr}
    >
      {showAvatar && (
        <div className={styles.avatarSlot}>{last && <SideAvatar userId={message.authorId} />}</div>
      )}
      <div className={styles.column}>
        <div className={styles.bubbleLine}>
          <div className={styles.bubble} data-tail={last || undefined} {...longPress}>
            {group && !own && first && <AuthorName userId={message.authorId} />}
            {message.replyTo && <ReplyQuote reply={message.replyTo} onQuote={actions.onQuote} />}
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
          {actionable && !touch && (
            <HoverActions
              message={message}
              meId={meId}
              actions={actions}
              onPickerChange={setPickerOpen}
            />
          )}
        </div>
        {message.reactions.length > 0 && (
          <Reactions
            message={message}
            meId={meId}
            touch={touch}
            onOpenReactors={actions.onOpenReactors}
          />
        )}
        {status === 'failed' && message.clientId && (
          <div className={styles.failed} title={message.error}>
            <Icon name="warning" size={16} />
            <span>{message.error ? `Не отправлено: ${message.error}` : 'Не отправлено.'}</span>
            <button
              type="button"
              className={styles.retry}
              onClick={() => actions.onRetry(message.clientId!)}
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
    a.meId === b.meId &&
    a.touch === b.touch &&
    a.highlighted === b.highlighted &&
    a.actions === b.actions &&
    sameMessage(a.message, b.message),
)
