import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
} from 'react'
import { Link, useMatch } from 'react-router'
import { loadFirst, loadMore, useChatIds, useChatsStore } from '@/entities/chat'
import { useSessionStore } from '@/entities/session'
import { userColorKey } from '@/entities/user'
import { useBreakpoint } from '@/shared/hooks/useBreakpoint'
import { useRealtimeStatus } from '@/shared/realtime'
import {
  Avatar,
  Button,
  EmptyState,
  Icon,
  IconButton,
  Logo,
  PageError,
  Skeleton,
  Spinner,
} from '@/shared/ui'
import { ChatListItem } from './ChatListItem'
import styles from './ChatList.module.css'

/** Сколько скелетонов показывать при первой загрузке (B4). */
const SKELETON_ROWS = 8

/**
 * Диалоги «Новый чат» и «Создать группу» появятся в Ф6. Пока кнопки неактивны;
 * Ф6 включит их здесь и отрисует диалоги в ChatList по состоянию `dialog`.
 */
const DIALOGS_READY = false

type ChatListDialog = 'newChat' | 'createGroup' | null

function startOfToday(): number {
  const now = new Date()
  return new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
}

/** Полночь текущего дня; меняется, когда наступает новый день (время в строках «Вчера»). */
function useToday(): number {
  const [today, setToday] = useState(startOfToday)
  useEffect(() => {
    const timer = setInterval(() => setToday(startOfToday()), 60_000)
    return () => clearInterval(timer)
  }, [])
  return today
}

/** Через сколько показать баннер, если связь так и не установилась с открытия экрана, мс. */
const FIRST_CONNECT_GRACE_MS = 5000

/**
 * Показывать ли баннер «Нет соединения» (B5). Первое подключение после входа — это ещё не
 * обрыв: пока источник ни разу не был `online`, баннер ждёт FIRST_CONNECT_GRACE_MS.
 * `offline` (браузер без сети) показывается сразу.
 */
function useConnectionBanner(): boolean {
  const status = useRealtimeStatus()
  const [wasOnline, setWasOnline] = useState(status === 'online')
  const [graceOver, setGraceOver] = useState(false)
  if (status === 'online' && !wasOnline) setWasOnline(true)
  useEffect(() => {
    const timer = setTimeout(() => setGraceOver(true), FIRST_CONNECT_GRACE_MS)
    return () => clearTimeout(timer)
  }, [])
  if (status === 'offline') return true
  return status === 'reconnecting' && (wasOnline || graceOver)
}

/**
 * Левая колонка: шапка списка, баннеры состояния, список чатов (DESIGN.md §2.2, B1–B5).
 *
 * Прокручивается собственный контейнер (шапка не уезжает). На ширине < 768 каркас прячет
 * колонку через `display: none`, и браузер забывает прокрутку — позиция запоминается
 * и восстанавливается, когда колонка снова видна.
 */
export function ChatList() {
  const status = useChatsStore((s) => s.status)
  const hasMore = useChatsStore((s) => s.hasMore)
  const loadingMore = useChatsStore((s) => s.loadingMore)
  const moreError = useChatsStore((s) => s.moreError)
  const ids = useChatIds()
  const connection = useConnectionBanner()
  const breakpoint = useBreakpoint()
  const me = useSessionStore((s) => s.user)
  const today = useToday()

  const match = useMatch('/chats/:chatId/*')
  const selectedId = match ? Number(match.params.chatId) : null

  // Ф6: подключить диалоги — `const [dialog, setDialog]` и
  // <NewChatDialog open={dialog === 'newChat'} onClose={closeDialog} />,
  // <CreateGroupDialog open={dialog === 'createGroup'} onClose={closeDialog} />.
  const [, setDialog] = useState<ChatListDialog>(null)
  const openNewChat = () => setDialog('newChat')
  const openCreateGroup = () => setDialog('createGroup')

  useEffect(() => {
    if (useChatsStore.getState().status === 'idle') void loadFirst()
  }, [])

  // ——— Прокрутка: свой контейнер, позиция переживает скрытие колонки ———
  const scrollRef = useRef<HTMLDivElement>(null)
  const savedScroll = useRef(0)
  const onScroll = useCallback(() => {
    const el = scrollRef.current
    // Скрытая колонка (display: none) сообщает 0 — это не прокрутка пользователя.
    if (el && el.clientHeight > 0) savedScroll.current = el.scrollTop
  }, [])
  useLayoutEffect(() => {
    const el = scrollRef.current
    if (!el) return
    let visible = el.clientHeight > 0
    const observer = new ResizeObserver(() => {
      const nowVisible = el.clientHeight > 0
      if (nowVisible && !visible) el.scrollTop = savedScroll.current
      visible = nowVisible
    })
    observer.observe(el)
    return () => observer.disconnect()
  }, [])

  // ——— Подгрузка следующей страницы, когда низ списка близко ———
  const sentinelRef = useRef<HTMLDivElement>(null)
  const canLoadMore = status === 'ready' && hasMore && !loadingMore && !moreError
  useEffect(() => {
    const sentinel = sentinelRef.current
    if (!canLoadMore || !sentinel) return
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) void loadMore()
      },
      { root: scrollRef.current, rootMargin: '0px 0px 300px 0px' },
    )
    observer.observe(sentinel)
    return () => observer.disconnect()
  }, [canLoadMore, ids.length])

  // ——— Клавиатура: стрелки, Home/End между строками; Enter открывает ссылку сам ———
  const onListKeyDown = (event: KeyboardEvent<HTMLUListElement>) => {
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
    const rows = Array.from(
      event.currentTarget.querySelectorAll<HTMLAnchorElement>('a[data-chat-row]'),
    )
    if (rows.length === 0) return
    const index = rows.indexOf(document.activeElement as HTMLAnchorElement)
    let next = index
    if (event.key === 'ArrowDown') next = index < 0 ? 0 : Math.min(index + 1, rows.length - 1)
    if (event.key === 'ArrowUp') next = index < 0 ? 0 : Math.max(index - 1, 0)
    if (event.key === 'Home') next = 0
    if (event.key === 'End') next = rows.length - 1
    event.preventDefault()
    rows[next]?.focus()
  }

  const avatarSize = breakpoint === 'xs' ? 40 : 48
  const disconnected = connection
  const retry = () => void loadFirst()

  let body
  if (status === 'idle' || status === 'loading') {
    body = (
      <div className={styles.skeletons} aria-busy="true">
        <span className="visually-hidden" role="status">
          Загружаем чаты…
        </span>
        {Array.from({ length: SKELETON_ROWS }, (_, i) => (
          <Skeleton key={i} variant="chatItem" />
        ))}
      </div>
    )
  } else if (status === 'error') {
    body = (
      <PageError
        className={styles.state}
        title="Не удалось загрузить чаты"
        text="Проверьте соединение и попробуйте ещё раз"
        action={
          <Button iconLeft="refresh" onClick={retry}>
            Повторить
          </Button>
        }
      />
    )
  } else if (ids.length === 0) {
    body = (
      <EmptyState
        className={styles.state}
        size="panel"
        icon="chat"
        title="Пока нет чатов"
        text="Напишите кому-нибудь из друзей или соберите группу"
        action={
          <div className={styles.emptyActions}>
            <Button iconLeft="plus" disabled={!DIALOGS_READY} onClick={openNewChat}>
              Новый чат
            </Button>
            <Button
              variant="secondary"
              iconLeft="users"
              disabled={!DIALOGS_READY}
              onClick={openCreateGroup}
            >
              Создать группу
            </Button>
          </div>
        }
      />
    )
  } else {
    body = (
      <>
        <ul role="list" className={styles.list} onKeyDown={onListKeyDown}>
          {ids.map((id) => (
            <ChatListItem
              key={id}
              chatId={id}
              selected={id === selectedId}
              avatarSize={avatarSize}
              today={today}
            />
          ))}
        </ul>
        <div ref={sentinelRef} className={styles.sentinel} aria-hidden="true" />
        {loadingMore && (
          <div className={styles.more}>
            <Spinner size={20} label="Загружаем ещё чаты" />
          </div>
        )}
        {moreError && !loadingMore && (
          <div className={styles.more}>
            <span className={styles.moreText}>Не удалось загрузить.</span>
            <Button variant="text" size="s" iconLeft="refresh" onClick={() => void loadMore()}>
              Повторить
            </Button>
          </div>
        )}
      </>
    )
  }

  return (
    <div className={styles.root}>
      <header className={styles.header}>
        <span className={styles.logo}>
          <Logo />
        </span>
        <IconButton
          icon="plus"
          label="Новый чат"
          variant="secondary"
          disabled={!DIALOGS_READY}
          onClick={openNewChat}
        />
        {me && (
          <Link to="/settings" aria-label="Настройки" title="Настройки" className={styles.profile}>
            <Avatar name={me.name} colorKey={userColorKey(me.id)} size={32} />
          </Link>
        )}
      </header>

      {status === 'error' && (
        <div className={styles.banner} data-variant="danger" role="alert">
          <Icon name="warning" size={16} />
          <span className={styles.bannerText}>Не удалось загрузить чаты.</span>
          <button type="button" className={styles.bannerAction} onClick={retry}>
            <Icon name="refresh" size={16} />
            Повторить
          </button>
        </div>
      )}
      {disconnected && (
        <div className={styles.banner} data-variant="warning" role="status">
          <Spinner size={16} />
          <span className={styles.bannerText}>Нет соединения. Переподключаемся…</span>
        </div>
      )}

      <div ref={scrollRef} className={styles.scroller} onScroll={onScroll}>
        {body}
      </div>
    </div>
  )
}
