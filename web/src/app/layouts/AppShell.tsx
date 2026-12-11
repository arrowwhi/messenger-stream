import type { ReactNode } from 'react'
import { Outlet, useLocation, useMatch, useMatches, useNavigate } from 'react-router'
import styles from './AppShell.module.css'

/** Данные маршрута (route.handle), которые читает каркас. */
export interface ShellRouteHandle {
  /** Правая панель для этого маршрута (например, информация о группе). */
  aside?: ReactNode
}

export interface AppShellProps {
  /** Левая колонка: шапка и список чатов. */
  list?: ReactNode
  /** Над списком: баннер «Нет соединения», запрос уведомлений. */
  banner?: ReactNode
  /** Правая панель 360 px. По умолчанию — из handle.aside текущего маршрута. */
  aside?: ReactNode
  /** Развёрнутый звонок — показывается вместо переписки. */
  callStage?: ReactNode
  /** Свёрнутый звонок: десктоп — полоса над правой колонкой, мобильный — полоса 48 px вверху. */
  callBar?: ReactNode
  /**
   * На экране звонок или входящий вызов: на низком экране (высота < 500) список чатов
   * скрывается, звонок занимает всё окно (DESIGN.md §1.4).
   */
  callFocus?: boolean
  /** Содержимое вместо <Outlet /> (для витрины). */
  children?: ReactNode
  /** Какой экран показывать на мобильном. По умолчанию: /chats — список, глубже — содержимое. */
  mobileView?: 'list' | 'content'
  /** Закрытие правой панели (клик по затемнению). По умолчанию — на уровень выше по адресу. */
  onAsideClose?: () => void
}

/**
 * Каркас приложения (DESIGN.md §1.4): список чатов слева, содержимое справа,
 * правая панель — рядом или поверх, свёрнутый звонок — полосой.
 *
 * < 768 px — один экран за раз; 768–1023 — список 300 px, панель поверх;
 * ≥ 1024 — список clamp(300px, 26vw, 360px), панель рядом, если переписке
 * остаётся ≥ 480 px (container query), иначе поверх.
 */
export function AppShell({
  list,
  banner,
  aside,
  callStage,
  callBar,
  callFocus = false,
  children,
  mobileView,
  onAsideClose,
}: AppShellProps) {
  const matches = useMatches()
  const atChatList = useMatch('/chats') !== null
  const navigate = useNavigate()
  const { pathname } = useLocation()

  const routeAside = matches
    .map((match) => (match.handle as ShellRouteHandle | undefined)?.aside)
    .filter(Boolean)
    .at(-1)
  // Развёрнутый звонок заменяет переписку вместе с её правой панелью; на мобильном он
  // всегда на экране, даже со списка чатов (принятый входящий).
  const asideContent = callStage ? undefined : (aside ?? routeAside)
  const view = callStage
    ? 'content'
    : asideContent
      ? 'aside'
      : (mobileView ?? (atChatList ? 'list' : 'content'))

  const closeAside = onAsideClose ?? (() => navigate(pathname.replace(/\/[^/]+\/?$/, '') || '/'))

  return (
    <div className={styles.shell} data-view={view} data-call-focus={callFocus || undefined}>
      {callBar && <div className={styles.callBar}>{callBar}</div>}

      <nav className={styles.list} aria-label="Чаты">
        {banner && <div className={styles.banner}>{banner}</div>}
        <div className={styles.listBody}>{list}</div>
      </nav>

      <div className={styles.work}>
        <main className={styles.content}>{callStage ?? children ?? <Outlet />}</main>
        {asideContent && (
          <>
            <div className={styles.backdrop} aria-hidden="true" onClick={closeAside} />
            <aside className={styles.aside}>{asideContent}</aside>
          </>
        )}
      </div>
    </div>
  )
}
