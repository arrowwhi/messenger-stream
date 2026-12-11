// Лента переписки: окно истории, подгрузка вверх и вниз, удержание позиции,
// разделитель непрочитанных, кнопка «вниз», учёт прочтения.
//
// Виртуализации нет намеренно: страницы по 50, текстовые пузыри, даже 1000+ строк
// браузер держит спокойно; строкам задан `content-visibility: auto`, чтобы невидимые не
// рисовались. Виртуализация ломает якорение прокрутки и поиск по странице (Ctrl+F).
//
// Прокрутка:
// - открытие с непрочитанными — к разделителю «Непрочитанные сообщения», иначе вниз;
// - подгрузка старых — позиция держится по первой строке, которая была сверху до вставки
//   (замер до вставки, восстановление в useLayoutEffect после); если браузер уже сдвинул
//   прокрутку сам (overflow-anchor), поправка равна нулю;
// - новые сообщения — вниз, только если пользователь был у низа (порог 80 px);
//   своё отправленное — вниз всегда.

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
  useConversationStore,
  usePendingMessages,
  type FeedRow,
} from '@/entities/message'
import { useReadTracking } from '@/features/read-tracking'
import { retryMessage } from '@/features/send-message'
import { Button, CountBadge, Divider, EmptyState, Icon, Skeleton, Spinner } from '@/shared/ui'
import { MessageBubble } from './MessageBubble'
import { SystemMessage } from './SystemMessage'
import styles from './MessageFeed.module.css'

/** «У низа», если до конца прокрутки меньше этого, px. */
const BOTTOM_THRESHOLD = 80
/** Подгружать старое заранее — когда до верха осталось столько, px. */
const PRELOAD_MARGIN = 600

export interface MessageFeedHandle {
  /** Своё сообщение поставлено в отправку: показать низ ленты. */
  ownMessageSent(): void
}

export interface MessageFeedProps {
  chat: S['Chat']
  meId: number
  ref?: Ref<MessageFeedHandle>
}

function anchorKey(rows: FeedRow[]): string | null {
  for (const row of rows) if (row.type === 'message' || row.type === 'system') return row.key
  return null
}

function rowNode(list: HTMLElement | null, key: string): HTMLElement | null {
  return list?.querySelector<HTMLElement>(`[data-row-key="${CSS.escape(key)}"]`) ?? null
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
  const loadOlder = useConversationStore((s) => s.loadOlder)
  const loadNewer = useConversationStore((s) => s.loadNewer)
  const jumpToLatest = useConversationStore((s) => s.jumpToLatest)
  const retryOpen = useConversationStore((s) => s.retryOpen)
  const pending = usePendingMessages(chatId)

  const rows = useMemo(
    () =>
      buildFeed(items, pending, {
        meId,
        unreadAfterId,
        othersLastReadId: chat.others_last_read_message_id,
      }),
    [items, pending, meId, unreadAfterId, chat.others_last_read_message_id],
  )

  const scrollerRef = useRef<HTMLDivElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const contentRef = useRef<HTMLDivElement>(null)
  const topRef = useRef<HTMLDivElement>(null)
  const bottomRef = useRef<HTMLDivElement>(null)

  /** Держаться низа: пользователь у низа окна, которое доходит до конца истории. */
  const stick = useRef(true)
  /** Своё отправлено — после ближайшей отрисовки прокрутить вниз. */
  const forceBottom = useRef(false)
  /** Последняя известная прокрутка (обновляется в onScroll). */
  const scrollTop = useRef(0)
  /** Первая строка окна до изменения и её положение относительно видимой области. */
  const anchor = useRef<{ key: string; offsetTop: number } | null>(null)
  /** Окно, для которого уже выставлена начальная прокрутка. */
  const positionedSeq = useRef(0)
  const firstPositioning = useRef(true)
  const hasMoreAfterRef = useRef(hasMoreAfter)
  const topVisible = useRef(false)
  const bottomVisible = useRef(false)

  const [nearBottom, setNearBottom] = useState(true)

  useReadTracking(scrollerRef, chatId, meId, rows)

  const onRetry = useCallback(
    (clientId: string) => retryMessage(chatId, clientId, meId),
    [chatId, meId],
  )

  const scrollToBottom = useCallback(() => {
    const el = scrollerRef.current
    if (!el) return
    el.scrollTop = el.scrollHeight
    scrollTop.current = el.scrollTop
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

  const onScroll = () => {
    const el = scrollerRef.current
    if (!el) return
    scrollTop.current = el.scrollTop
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
      if (divider) {
        el.scrollTop = Math.max(0, divider.offsetTop - 8)
        scrollTop.current = el.scrollTop
        stick.current = false
      } else {
        stick.current = !hasMoreAfter
        scrollToBottom()
      }
      forceBottom.current = false
    } else {
      const prev = anchor.current
      const node = prev ? rowNode(listRef.current, prev.key) : null
      if (prev && node && node.offsetTop !== prev.offsetTop) {
        // Сверху вставили строки: вернуть первую прежнюю строку на её место на экране.
        // Если браузер уже сдвинул прокрутку сам, разница будет нулевой.
        el.scrollTop = node.offsetTop - (prev.offsetTop - scrollTop.current)
        scrollTop.current = el.scrollTop
      }
      if (forceBottom.current || stick.current) {
        forceBottom.current = false
        scrollToBottom()
      }
    }

    const key = anchorKey(rows)
    const node = key ? rowNode(listRef.current, key) : null
    anchor.current = key && node ? { key, offsetTop: node.offsetTop } : null
  }, [rows, status, windowSeq, hasMoreAfter, scrollToBottom])

  // Высота содержимого меняется и без новых строк (шрифт, content-visibility, реакции):
  // если держимся низа — остаёмся внизу.
  useEffect(() => {
    const content = contentRef.current
    if (!content) return
    const observer = new ResizeObserver(() => {
      if (stick.current) scrollToBottom()
    })
    observer.observe(content)
    return () => observer.disconnect()
  }, [status, scrollToBottom])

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
            <div key={row.key} className={styles.item} data-row-key={row.key}>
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
                  onRetry={onRetry}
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
        aria-busy={status === 'loading' || olderStatus === 'loading' || undefined}
        tabIndex={0}
        onScroll={onScroll}
      >
        <div
          className={styles.column}
          data-center={status === 'error' || (status === 'ready' && rows.length === 0) || undefined}
        >
          {body}
        </div>
      </div>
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
    </div>
  )
}
