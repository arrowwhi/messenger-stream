// Лента переписки: окно истории, подгрузка вверх и вниз, удержание позиции,
// разделитель непрочитанных, кнопка «вниз», учёт прочтения.
//
// Виртуализации нет намеренно: страницы по 50, текстовые пузыри, даже 1000+ строк
// браузер держит спокойно, а виртуализация ломает удержание прокрутки и поиск по
// странице (Ctrl+F). `content-visibility: auto` у строк тоже не используется: высоты
// невидимых строк уточняются только при прокрутке к ним, и лента «прыгает» при
// прокрутке вверх и при вставке старых сообщений (проверено в Chrome).
//
// Прокрутка:
// - открытие с непрочитанными — к разделителю «Непрочитанные сообщения», иначе вниз;
// - подгрузка старых — замер первой видимой строки до вставки (подписка на стор, DOM ещё
//   прежний) и возврат её на то же место после (useLayoutEffect, до показа кадра).
//   Поправка считается по экранному положению строки, поэтому со встроенным якорением
//   браузера (overflow-anchor) не складывается: если браузер уже сдвинул, она нулевая;
//   а изменения высоты выше экрана после вставки (имена, шрифт) держит уже он;
// - новые сообщения — вниз, только если пользователь был у низа (порог 80 px);
//   своё отправленное — вниз всегда;
// - переход по цитате: исходное в окне — плавная прокрутка к нему; нет — окно заменяется
//   на `around=<id>` (jumpTo), и исходное держится по центру, как разделитель
//   непрочитанных, пока пользователь не тронет ленту. Исходное подсвечивается ~1.5 с.

import {
  useCallback,
  useEffect,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type Ref,
} from 'react'
import type { S } from '@/api'
import {
  buildFeed,
  myReaction,
  useConversationStore,
  usePendingMessages,
  type Emoji,
  type FeedMessage,
} from '@/entities/message'
import { reactToMessage } from '@/features/react-to-message'
import { useReadTracking } from '@/features/read-tracking'
import { retryMessage, startReply } from '@/features/send-message'
import { useMediaQuery } from '@/shared/hooks/useMediaQuery'
import {
  BottomSheet,
  Button,
  CountBadge,
  Divider,
  EmptyState,
  Icon,
  Skeleton,
  Spinner,
  toast,
} from '@/shared/ui'
import { MessageBubble, type MessageActions } from './MessageBubble'
import { ReactionPicker } from './ReactionPicker'
import { ReactorsList } from './ReactorsList'
import { SystemMessage } from './SystemMessage'
import styles from './MessageFeed.module.css'

/** «У низа», если до конца прокрутки меньше этого, px. */
const BOTTOM_THRESHOLD = 80
/** Подгружать старое заранее — когда до верха осталось столько, px. */
const PRELOAD_MARGIN = 600
/** Подсветка исходного сообщения после перехода по цитате, мс. */
const HIGHLIGHT_MS = 1500
/** Нет наведения — телефон или планшет: действия по долгому нажатию, списки листом. */
const TOUCH_QUERY = '(hover: none)'
const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)'

export interface MessageFeedHandle {
  /** Своё сообщение поставлено в отправку: показать низ ленты. */
  ownMessageSent(): void
}

export interface MessageFeedProps {
  chat: S['Chat']
  meId: number
  ref?: Ref<MessageFeedHandle>
}

/** Строка, которую лента держит на месте: разделитель — у верха, исходное цитаты — по центру. */
interface Pin {
  key: string
  align: 'top' | 'center'
}

/** Лист на сенсорных экранах: действия над сообщением или «кто поставил». */
type Sheet =
  { type: 'actions'; messageId: number } | { type: 'reactors'; messageId: number; emoji: Emoji }

/** Строка ленты с сообщением по его id. */
function messageRowNode(list: HTMLElement | null, messageId: number): HTMLElement | null {
  const bubble = list?.querySelector<HTMLElement>(`[data-mid="${messageId}"]`)
  return bubble?.closest<HTMLElement>('[data-row-key]') ?? null
}

/** Положение прокрутки, при котором строка стоит у верха или по центру видимой области. */
function pinTop(scroller: HTMLElement, node: HTMLElement, align: Pin['align']): number {
  if (align === 'top') return Math.max(0, node.offsetTop - 8)
  return Math.max(0, node.offsetTop - (scroller.clientHeight - node.offsetHeight) / 2)
}

function copyText(text: string): void {
  if (!navigator.clipboard) {
    toast.show({ tone: 'error', text: 'Не удалось скопировать' })
    return
  }
  navigator.clipboard.writeText(text).then(
    () => toast.show({ tone: 'success', text: 'Текст скопирован' }),
    () => toast.show({ tone: 'error', text: 'Не удалось скопировать' }),
  )
}

/** Первая видимая строка ленты и её отступ от верха видимой области. */
interface VisibleAnchor {
  key: string
  top: number
}

function rowNode(list: HTMLElement | null, key: string): HTMLElement | null {
  return list?.querySelector<HTMLElement>(`[data-row-key="${CSS.escape(key)}"]`) ?? null
}

/** Замер до вставки: первая строка, видимая в ленте, и её положение на экране. */
function captureAnchor(scroller: HTMLElement, list: HTMLElement | null): VisibleAnchor | null {
  if (!list) return null
  const top = scroller.getBoundingClientRect().top
  for (const node of list.children) {
    const rect = node.getBoundingClientRect()
    const key = (node as HTMLElement).dataset.rowKey
    if (rect.bottom > top && key) return { key, top: rect.top - top }
  }
  return null
}

function FeedSkeleton() {
  return (
    <div className={styles.skeleton} aria-hidden="true">
      <Skeleton variant="bubble" width="45%" />
      <Skeleton variant="bubble" width="60%" className={styles.skeletonOwn} />
      <Skeleton variant="bubble" width="35%" />
      <Skeleton variant="bubble" width="55%" />
      <Skeleton variant="bubble" width="40%" className={styles.skeletonOwn} />
    </div>
  )
}

function LoadError({ onRetry }: { onRetry: () => void }) {
  return (
    <p className={styles.edgeError}>
      Не удалось загрузить.{' '}
      <button type="button" className={styles.edgeRetry} onClick={onRetry}>
        Повторить
      </button>
    </p>
  )
}

export function MessageFeed({ chat, meId, ref }: MessageFeedProps) {
  const chatId = chat.id
  const group = chat.type === 'group'
  const status = useConversationStore((s) => s.status)
  const items = useConversationStore((s) => s.items)
  const hasMoreBefore = useConversationStore((s) => s.hasMoreBefore)
  const hasMoreAfter = useConversationStore((s) => s.hasMoreAfter)
  const olderStatus = useConversationStore((s) => s.olderStatus)
  const newerStatus = useConversationStore((s) => s.newerStatus)
  const unreadAfterId = useConversationStore((s) => s.unreadAfterId)
  const windowSeq = useConversationStore((s) => s.windowSeq)
  const jumping = useConversationStore((s) => s.jumping)
  const loadOlder = useConversationStore((s) => s.loadOlder)
  const loadNewer = useConversationStore((s) => s.loadNewer)
  const jumpToLatest = useConversationStore((s) => s.jumpToLatest)
  const retryOpen = useConversationStore((s) => s.retryOpen)
  const jumpTo = useConversationStore((s) => s.jumpTo)
  const pending = usePendingMessages(chatId)
  const touch = useMediaQuery(TOUCH_QUERY)

  const rows = useMemo(
    () =>
      buildFeed(items, pending, {
        meId,
        unreadAfterId,
        othersLastReadId: chat.others_last_read_message_id,
      }),
    [items, pending, meId, unreadAfterId, chat.others_last_read_message_id],
  )

  const hasRows = rows.length > 0
  const scrollerRef = useRef<HTMLDivElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const contentRef = useRef<HTMLDivElement>(null)
  const topRef = useRef<HTMLDivElement>(null)
  const bottomRef = useRef<HTMLDivElement>(null)

  /** Держаться низа: пользователь у низа окна, которое доходит до конца истории. */
  const stick = useRef(true)
  /** Своё отправлено — после ближайшей отрисовки прокрутить вниз. */
  const forceBottom = useRef(false)
  /** Замер перед вставкой старых сообщений (см. подписку на стор ниже). */
  const anchor = useRef<VisibleAnchor | null>(null)
  /** Окно, для которого уже выставлена начальная прокрутка. */
  const positionedSeq = useRef(0)
  const firstPositioning = useRef(true)
  const hasMoreAfterRef = useRef(hasMoreAfter)
  /**
   * Строка, которую держим у верха после открытия (разделитель непрочитанных), пока
   * пользователь сам не тронет ленту: высоты строк уточняются после первой отрисовки
   * (шрифт, имена авторов), и без этого разделитель уезжает.
   */
  const pin = useRef<Pin | null>(null)
  /** Переход по цитате ждёт окна `around`: после его отрисовки встать на это сообщение. */
  const jumpTarget = useRef<number | null>(null)
  const topVisible = useRef(false)
  const bottomVisible = useRef(false)

  const [nearBottom, setNearBottom] = useState(true)
  const [highlightId, setHighlightId] = useState<number | null>(null)
  const highlightTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const [sheet, setSheet] = useState<Sheet | null>(null)
  // Сообщение или реакция листа пропали (окно сменилось, реакцию сняли) — сбросить само
  // состояние, а не только скрыть лист: иначе он откроется снова, когда данные вернутся.
  if (sheet && !sheetTargetExists(sheet, items)) setSheet(null)

  useReadTracking(scrollerRef, chatId, meId, rows)

  useEffect(() => () => clearTimeout(highlightTimer.current), [])

  const highlight = useCallback((messageId: number) => {
    clearTimeout(highlightTimer.current)
    // Сброс и повторная установка в следующем кадре перезапускают анимацию подсветки.
    setHighlightId(null)
    requestAnimationFrame(() => {
      setHighlightId(messageId)
      highlightTimer.current = setTimeout(() => setHighlightId(null), HIGHLIGHT_MS)
    })
  }, [])

  const scrollToBottom = useCallback(() => {
    const el = scrollerRef.current
    if (!el) return
    el.scrollTop = el.scrollHeight
  }, [])

  useImperativeHandle(
    ref,
    () => ({
      ownMessageSent() {
        forceBottom.current = true
        stick.current = true
        if (hasMoreAfterRef.current) void jumpToLatest()
      },
    }),
    [jumpToLatest],
  )

  const alignPin = useCallback(() => {
    const el = scrollerRef.current
    const current = pin.current
    const node = current ? rowNode(listRef.current, current.key) : null
    if (!el || !node || !current) return
    el.scrollTop = pinTop(el, node, current.align)
  }, [])

  /** Переход по цитате к исходному сообщению. */
  const goToMessage = useCallback(
    async (messageId: number) => {
      const el = scrollerRef.current
      const node = messageRowNode(listRef.current, messageId)
      if (el && node) {
        pin.current = null
        jumpTarget.current = null
        const smooth = !window.matchMedia(REDUCED_MOTION_QUERY).matches
        el.scrollTo({ top: pinTop(el, node, 'center'), behavior: smooth ? 'smooth' : 'auto' })
        highlight(messageId)
        return
      }
      jumpTarget.current = messageId
      const result = await jumpTo(messageId)
      if (jumpTarget.current === messageId) {
        // Окно не менялось (сообщение успело появиться в нём или его нет вовсе).
        jumpTarget.current = null
        const found = result === 'ok' ? messageRowNode(listRef.current, messageId) : null
        if (found && scrollerRef.current) {
          scrollerRef.current.scrollTop = pinTop(scrollerRef.current, found, 'center')
        }
      }
      if (result === 'ok') highlight(messageId)
      else if (result === 'missing') toast.show({ text: 'Сообщение недоступно' })
      else if (result === 'error')
        toast.show({ tone: 'error', text: 'Не удалось загрузить сообщение' })
    },
    [jumpTo, highlight],
  )

  const goToMessageRef = useRef(goToMessage)
  useLayoutEffect(() => {
    goToMessageRef.current = goToMessage
  })

  // Действия пузыря: один объект на ленту, чтобы memo пузырей не сбрасывался.
  const actions = useMemo<MessageActions>(
    () => ({
      onRetry: (clientId) => retryMessage(chatId, clientId, meId),
      onReply: (message: FeedMessage) => {
        setSheet(null)
        if (message.id === null) return
        startReply(chatId, { id: message.id, author_id: message.authorId, text: message.text })
      },
      onReact: (message, emoji) => {
        setSheet(null)
        if (message.id !== null) reactToMessage(chatId, message.id, emoji, meId)
      },
      onQuote: (messageId) => void goToMessageRef.current(messageId),
      onOpenSheet: (message) => {
        if (message.id !== null) setSheet({ type: 'actions', messageId: message.id })
      },
      onOpenReactors: (message, emoji) => {
        if (message.id !== null) setSheet({ type: 'reactors', messageId: message.id, emoji })
      },
    }),
    [chatId, meId],
  )

  /** Пользователь сам взялся за ленту — больше не держим разделитель. */
  const releasePin = () => {
    pin.current = null
  }

  const onScroll = () => {
    const el = scrollerRef.current
    if (!el) return
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < BOTTOM_THRESHOLD
    stick.current = atBottom && !hasMoreAfterRef.current
    setNearBottom(atBottom)
  }

  // После каждой отрисовки окна: начальная прокрутка, удержание при подгрузке сверху,
  // прокрутка вниз на новое.
  useLayoutEffect(() => {
    hasMoreAfterRef.current = hasMoreAfter
    const el = scrollerRef.current
    if (!el || status !== 'ready') return

    if (positionedSeq.current !== windowSeq) {
      // Окно заменено целиком (открытие, «вниз»).
      positionedSeq.current = windowSeq
      const divider = firstPositioning.current
        ? el.querySelector<HTMLElement>('[data-row-key="unread"]')
        : null
      firstPositioning.current = false
      const target = jumpTarget.current
      jumpTarget.current = null
      const targetNode = target !== null ? messageRowNode(listRef.current, target) : null
      if (targetNode?.dataset.rowKey) {
        // Окно `around` для перехода по цитате: исходное — по центру.
        pin.current = { key: targetNode.dataset.rowKey, align: 'center' }
        stick.current = false
        alignPin()
      } else if (divider) {
        pin.current = { key: 'unread', align: 'top' }
        stick.current = false
        alignPin()
      } else {
        pin.current = null
        stick.current = !hasMoreAfter
        scrollToBottom()
      }
      forceBottom.current = false
    } else {
      const prev = anchor.current
      anchor.current = null
      const node = prev ? rowNode(listRef.current, prev.key) : null
      if (prev && node) {
        // Сверху вставили строки: вернуть замеренную строку на её место на экране.
        const top = node.getBoundingClientRect().top - el.getBoundingClientRect().top
        el.scrollTop += top - prev.top
      }
      if (forceBottom.current) pin.current = null
      if (pin.current) {
        alignPin()
      } else if (forceBottom.current || stick.current) {
        forceBottom.current = false
        scrollToBottom()
      }
    }
  }, [rows, status, windowSeq, hasMoreAfter, scrollToBottom, alignPin])

  // Замер до вставки старых сообщений. Подписка стора вызывается синхронно в set(), до
  // перерисовки React, — DOM ещё прежний, и замер точный при любой прокрутке.
  useEffect(
    () =>
      useConversationStore.subscribe((next, prev) => {
        const first = next.items[0]
        const before = prev.items[0]
        if (next.items === prev.items || next.windowSeq !== prev.windowSeq) return
        if (!first || !before || first.id >= before.id) return
        const el = scrollerRef.current
        if (el) anchor.current = captureAnchor(el, listRef.current)
      }),
    [],
  )

  // Высота содержимого меняется и без новых строк (шрифт, имена, реакции), высота ленты —
  // при росте поля ввода: если держимся низа — остаёмся внизу.
  useEffect(() => {
    const content = contentRef.current
    if (!content) return
    const observer = new ResizeObserver(() => {
      if (pin.current) alignPin()
      else if (stick.current) scrollToBottom()
    })
    observer.observe(content)
    // Сама лента тоже меняет высоту: растёт поле ввода, появляется баннер связи.
    if (scrollerRef.current) observer.observe(scrollerRef.current)
    return () => observer.disconnect()
  }, [status, hasRows, scrollToBottom, alignPin])

  // Подгрузка у краёв: сторожки сверху и снизу.
  const maybeLoad = useCallback(() => {
    const s = useConversationStore.getState()
    if (s.status !== 'ready') return
    if (topVisible.current && s.hasMoreBefore && s.olderStatus === 'idle') void loadOlder()
    if (bottomVisible.current && s.hasMoreAfter && s.newerStatus === 'idle') void loadNewer()
  }, [loadOlder, loadNewer])

  useEffect(() => {
    const root = scrollerRef.current
    if (!root || status !== 'ready') return
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.target === topRef.current) topVisible.current = entry.isIntersecting
          if (entry.target === bottomRef.current) bottomVisible.current = entry.isIntersecting
        }
        maybeLoad()
      },
      { root, rootMargin: `${PRELOAD_MARGIN}px 0px ${PRELOAD_MARGIN}px 0px` },
    )
    if (topRef.current) observer.observe(topRef.current)
    if (bottomRef.current) observer.observe(bottomRef.current)
    return () => observer.disconnect()
  }, [status, hasMoreAfter, maybeLoad])

  // Сторожка могла остаться в зоне после вставки — наблюдатель об этом не сообщит.
  useEffect(() => {
    maybeLoad()
  }, [items, maybeLoad])

  const onDown = () => {
    pin.current = null
    if (hasMoreAfter) {
      forceBottom.current = true
      void jumpToLatest()
      return
    }
    const el = scrollerRef.current
    el?.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
  }

  const showDown = status === 'ready' && (!nearBottom || hasMoreAfter)
  const unread = chat.unread_count

  let body
  if (status === 'loading' || status === 'idle') {
    body = <FeedSkeleton />
  } else if (status === 'error') {
    body = (
      <EmptyState
        icon="warning"
        title="Не удалось загрузить"
        text="Проверьте соединение и попробуйте ещё раз"
        action={
          <Button variant="secondary" iconLeft="refresh" onClick={() => void retryOpen()}>
            Повторить
          </Button>
        }
      />
    )
  } else if (rows.length === 0) {
    body = <EmptyState icon="chat" title="Сообщений пока нет" text="Напишите первое" />
  } else {
    body = (
      <div ref={contentRef} className={styles.content}>
        <div ref={topRef} className={styles.edge}>
          {hasMoreBefore ? (
            olderStatus === 'error' ? (
              <LoadError onRetry={() => void loadOlder()} />
            ) : (
              <Spinner size={20} label="Загружаем историю" />
            )
          ) : (
            <p className={styles.start}>Начало переписки</p>
          )}
        </div>
        <div ref={listRef} className={styles.list}>
          {rows.map((row) => (
            <div key={row.key} data-row-key={row.key}>
              {row.type === 'day' && <Divider label={row.label} className={styles.divider} />}
              {row.type === 'unread' && (
                <Divider
                  label="Непрочитанные сообщения"
                  className={`${styles.divider} ${styles.unread}`}
                />
              )}
              {row.type === 'system' && (
                <SystemMessage message={row.message} meId={meId} chatType={chat.type} />
              )}
              {row.type === 'message' && (
                <MessageBubble
                  message={row.message}
                  first={row.first}
                  last={row.last}
                  group={group}
                  meId={meId}
                  touch={touch}
                  highlighted={row.message.id !== null && row.message.id === highlightId}
                  actions={actions}
                />
              )}
            </div>
          ))}
        </div>
        {hasMoreAfter && (
          <div ref={bottomRef} className={styles.edge}>
            {newerStatus === 'error' ? (
              <LoadError onRetry={() => void loadNewer()} />
            ) : (
              <Spinner size={20} label="Загружаем новые сообщения" />
            )}
          </div>
        )}
      </div>
    )
  }

  return (
    <div className={styles.viewport}>
      <div
        ref={scrollerRef}
        className={styles.scroller}
        role="log"
        aria-live="polite"
        aria-relevant="additions"
        aria-label="Сообщения"
        aria-busy={status === 'loading' || olderStatus === 'loading' || jumping || undefined}
        tabIndex={0}
        onScroll={onScroll}
        onWheel={releasePin}
        onTouchStart={releasePin}
        onPointerDown={releasePin}
        onKeyDown={releasePin}
      >
        <div
          className={styles.column}
          data-center={status === 'error' || (status === 'ready' && rows.length === 0) || undefined}
        >
          {body}
        </div>
      </div>
      {jumping && (
        <div className={styles.jumping}>
          <Spinner size={20} label="Загружаем сообщение" />
        </div>
      )}
      {showDown && (
        <button
          type="button"
          className={styles.down}
          onClick={onDown}
          aria-label={unread > 0 ? `Вниз, непрочитанных: ${unread}` : 'Вниз'}
        >
          <Icon name="chevronDown" size={24} />
          <CountBadge count={unread} className={styles.downBadge} />
        </button>
      )}
      {touch && (
        <FeedSheet
          // Свой <dialog> на каждый лист: событие close закрытого листа приходит задачей
          // позже и не должно закрыть следующий, открытый сразу за ним (лист действий →
          // «кто поставил»).
          key={sheet ? `${sheet.type}:${sheet.messageId}` : 'none'}
          sheet={sheet}
          items={items}
          meId={meId}
          actions={actions}
          onClose={() => setSheet(null)}
        />
      )}
    </div>
  )
}

/** Есть ли в окне то, что показывает лист: текстовое сообщение и (для списка) реакция. */
function sheetTargetExists(sheet: Sheet, items: readonly S['Message'][]): boolean {
  const message = items.find((m) => m.id === sheet.messageId)
  if (!message || message.kind !== 'text') return false
  return sheet.type !== 'reactors' || message.reactions.some((r) => r.emoji === sheet.emoji)
}

interface FeedSheetProps {
  sheet: Sheet | null
  items: readonly S['Message'][]
  meId: number
  actions: MessageActions
  onClose: () => void
}

/**
 * Нижний лист ленты на сенсорных экранах: действия по долгому нажатию (реакции,
 * «Ответить», «Копировать текст») или список поставивших реакцию. Данные сообщения
 * берутся из окна — лист обновляется вместе с ним.
 */
function FeedSheet({ sheet, items, meId, actions, onClose }: FeedSheetProps) {
  const message = sheet ? items.find((m) => m.id === sheet.messageId) : undefined
  const open = sheet !== null && message !== undefined && message.kind === 'text'
  const feedMessage: FeedMessage | null =
    open && message
      ? {
          key: `m:${message.id}`,
          id: message.id,
          clientId: message.client_id,
          authorId: message.author_id,
          text: message.text ?? '',
          replyTo: message.reply_to,
          reactions: message.reactions,
          createdAt: message.created_at,
          own: message.author_id === meId,
          status: null,
        }
      : null
  const reaction =
    sheet?.type === 'reactors' ? message?.reactions.find((r) => r.emoji === sheet.emoji) : undefined
  const isReactors = sheet?.type === 'reactors'

  return (
    <BottomSheet
      open={open && (!isReactors || reaction !== undefined)}
      onClose={onClose}
      label={isReactors ? 'Кто поставил реакцию' : 'Действия с сообщением'}
    >
      {feedMessage && !isReactors && (
        <ReactionPicker
          variant="sheet"
          selected={myReaction(feedMessage.reactions, meId)}
          onPick={(emoji) => actions.onReact(feedMessage, emoji)}
          onReply={() => actions.onReply(feedMessage)}
          onCopy={() => {
            onClose()
            copyText(feedMessage.text)
          }}
        />
      )}
      {reaction && <ReactorsList reaction={reaction} meId={meId} />}
    </BottomSheet>
  )
}
