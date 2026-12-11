import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
} from 'react'
import { useSessionStore } from '@/entities/session'
import { useIsMobile } from '@/shared/hooks/useBreakpoint'
import { useMediaQuery } from '@/shared/hooks/useMediaQuery'
import { notifyTyping } from '@/shared/realtime'
import { IconButton } from '@/shared/ui'
import { clearDraft, readDraft, writeDraft } from '../lib/drafts'
import { cancelReply, useReplyDraft } from '../model/replyDraft'
import { MESSAGE_MAX_LENGTH, sendMessage } from '../model/sendQueue'
import { ReplyPanel } from './ReplyPanel'
import styles from './Composer.module.css'

/** Счётчик символов появляется ближе к лимиту. */
const COUNTER_FROM = 3500
/** Задержка записи черновика, мс. */
const DRAFT_DELAY_MS = 400
/** Нет наведения — телефон или планшет: Enter переносит строку, отправка — кнопкой. */
const TOUCH_QUERY = '(hover: none)'

export interface ComposerProps {
  chatId: number
  meId: number
  /** Сообщение поставлено в отправку (лента прокручивается вниз). */
  onSent?: () => void
  /** Место над полем: строка «печатает…». Панель ответа поле рисует само, под ней. */
  top?: ReactNode
}

/** Длина в символах (кодовых точках), как её считает сервер. */
function length(text: string): number {
  return Array.from(text).length
}

/**
 * Поле сообщения: авторост до 6 строк, Enter / Shift+Enter, черновик на чат, ответ на
 * сообщение (панель над полем), кадр «печатает…» при вводе.
 * Монтируется заново для каждого чата (key = chatId у родителя).
 */
export function Composer({ chatId, meId, onSent, top }: ComposerProps) {
  const [text, setText] = useState(() => readDraft(meId, chatId))
  const reply = useReplyDraft(chatId)
  const textareaRef = useRef<HTMLTextAreaElement>(null)
  const latest = useRef(text)
  const touch = useMediaQuery(TOUCH_QUERY)
  const mobile = useIsMobile()

  const trimmed = text.trim()
  const count = length(trimmed)
  const tooLong = count > MESSAGE_MAX_LENGTH
  const canSend = count > 0 && !tooLong

  // Авторост: высота по содержимому, предел в 6 строк задан в CSS (max-height).
  useLayoutEffect(() => {
    const el = textareaRef.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = `${el.scrollHeight}px`
  }, [text])

  // Черновик — с задержкой после ввода.
  useEffect(() => {
    latest.current = text
    const timer = setTimeout(() => writeDraft(meId, chatId, text), DRAFT_DELAY_MS)
    return () => clearTimeout(timer)
  }, [text, meId, chatId])

  // Уход из чата — дописать черновик сразу. После выхода из сессии не пишем: черновики
  // уже стёрты, а пользователь сброшен раньше, чем размонтируется поле.
  useEffect(
    () => () => {
      if (useSessionStore.getState().user?.id === meId) writeDraft(meId, chatId, latest.current)
    },
    [meId, chatId],
  )

  // «Ответить» у сообщения: фокус — в поле (на телефоне поднимается клавиатура).
  const replyId = reply?.id
  useEffect(() => {
    if (replyId !== undefined) textareaRef.current?.focus({ preventScroll: true })
  }, [replyId])

  const submit = () => {
    if (!canSend) return
    sendMessage(chatId, trimmed, meId, reply ?? undefined)
    cancelReply(chatId)
    setText('')
    latest.current = ''
    clearDraft(meId, chatId)
    onSent?.()
  }

  const onSubmit = (event: FormEvent) => {
    event.preventDefault()
    submit()
    textareaRef.current?.focus()
  }

  const onChange = (value: string) => {
    setText(value)
    // Троттлинг (не чаще раза в 3 с на чат) — внутри слоя realtime.
    if (value.trim() !== '') notifyTyping(chatId)
  }

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === 'Escape' && reply) {
      event.preventDefault()
      cancelReply(chatId)
      return
    }
    if (event.key !== 'Enter' || event.shiftKey || touch) return
    // Во время набора через IME (китайский, японский…) Enter подтверждает слово.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return
    event.preventDefault()
    submit()
  }

  return (
    <form className={styles.root} onSubmit={onSubmit}>
      <div className={styles.column}>
        {top && <div className={styles.top}>{top}</div>}
        {reply && (
          <ReplyPanel
            reply={reply}
            onCancel={() => {
              cancelReply(chatId)
              textareaRef.current?.focus()
            }}
          />
        )}
        <div className={styles.row}>
          <div className={styles.field} data-invalid={tooLong || undefined}>
            <textarea
              ref={textareaRef}
              className={styles.input}
              value={text}
              rows={1}
              placeholder="Сообщение"
              aria-label="Сообщение"
              aria-invalid={tooLong || undefined}
              aria-describedby={count >= COUNTER_FROM ? `composer-count-${chatId}` : undefined}
              enterKeyHint={touch ? 'enter' : 'send'}
              onChange={(event) => onChange(event.target.value)}
              onKeyDown={onKeyDown}
            />
            {count >= COUNTER_FROM && (
              <span
                id={`composer-count-${chatId}`}
                className={styles.counter}
                data-over={tooLong || undefined}
              >
                {tooLong
                  ? `Слишком длинное: ${count} из ${MESSAGE_MAX_LENGTH}`
                  : `${count} / ${MESSAGE_MAX_LENGTH}`}
              </span>
            )}
          </div>
          <IconButton
            type="submit"
            icon="send"
            label="Отправить"
            variant="primary"
            size={mobile ? 48 : 40}
            disabled={!canSend}
            // Нажатие на кнопку не забирает фокус у поля: клавиатура телефона не прячется.
            onPointerDown={(event) => event.preventDefault()}
          />
        </div>
      </div>
    </form>
  )
}
