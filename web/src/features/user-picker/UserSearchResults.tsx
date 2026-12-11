import { useEffect, useRef, useState, type ReactNode } from 'react'
import type { S } from '@/api'
import { loadErrorText } from './loadErrorText'
import { Button, Spinner } from '@/shared/ui'
import type { UserSearch } from './useUserSearch'
import { UserRowSkeleton } from './UserRow'
import styles from './UserPicker.module.css'

export interface UserSearchResultsProps {
  search: UserSearch
  /** Какие из загруженных показывать (например, только не-участников). */
  filter?: (user: S['User']) => boolean
  renderRow: (user: S['User']) => ReactNode
  /** Строки над пользователями (например, «Создать группу»). */
  before?: ReactNode
  /** Что показать, если после загрузки всех страниц показывать некого. */
  empty: ReactNode
  /** Подпись списка для экранного диктора. */
  label: string
}

/**
 * Результаты поиска пользователей: скелетоны, ошибка с «Повторить», список и
 * подгрузка следующей страницы, когда конец списка показался на экране.
 */
export function UserSearchResults({
  search,
  filter,
  renderRow,
  before,
  empty,
  label,
}: UserSearchResultsProps) {
  const sentinelRef = useRef<HTMLDivElement>(null)
  const [atEnd, setAtEnd] = useState(false)
  const visible = filter ? search.items.filter(filter) : search.items
  const ready = search.status === 'ready'

  useEffect(() => {
    const node = sentinelRef.current
    if (!node || !ready) return
    const observer = new IntersectionObserver(
      ([entry]) => setAtEnd(entry?.isIntersecting ?? false),
      { rootMargin: '200px 0px' },
    )
    observer.observe(node)
    return () => observer.disconnect()
  }, [ready])

  // Конец списка на экране — грузим следующую страницу (и снова, если после фильтра
  // показывать по-прежнему почти некого).
  const { hasMore, loadingMore, moreError, loadMore } = search
  useEffect(() => {
    if (ready && atEnd && hasMore && !loadingMore && !moreError) loadMore()
  }, [ready, atEnd, hasMore, loadingMore, moreError, loadMore, visible.length])

  if (search.status === 'error') {
    return (
      <div className={styles.results}>
        {before && <div role="list">{before}</div>}
        <div className={styles.message} role="alert">
          <p>{loadErrorText(search.error)}</p>
          <Button variant="secondary" size="s" iconLeft="refresh" onClick={search.retry}>
            Повторить
          </Button>
        </div>
      </div>
    )
  }

  if (search.status === 'loading') {
    return (
      <div className={styles.results} aria-busy="true" aria-label={label}>
        {before && <div role="list">{before}</div>}
        <span className="visually-hidden" role="status">
          Загрузка…
        </span>
        {Array.from({ length: 5 }, (_, i) => (
          <UserRowSkeleton key={i} />
        ))}
      </div>
    )
  }

  const nothing = visible.length === 0 && !hasMore
  return (
    <div className={styles.results}>
      <div role="list" aria-label={label} aria-busy={loadingMore || undefined}>
        {before}
        {visible.map((user) => (
          <div role="listitem" key={user.id}>
            {renderRow(user)}
          </div>
        ))}
      </div>
      {nothing && empty}
      <div ref={sentinelRef} className={styles.sentinel} aria-hidden="true" />
      {loadingMore && (
        <div className={styles.more} role="status" aria-label="Загрузка">
          <Spinner size={20} />
        </div>
      )}
      {moreError !== null && moreError !== undefined && !loadingMore && (
        <div className={styles.message} role="alert">
          <p>{loadErrorText(moreError)}</p>
          <Button variant="secondary" size="s" iconLeft="refresh" onClick={search.retry}>
            Повторить
          </Button>
        </div>
      )}
    </div>
  )
}
