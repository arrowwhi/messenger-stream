import { useCallback, useEffect, useRef, useState } from 'react'
import { api, isAborted, makePager, type Pager, type S } from '@/api'

/** Пауза после ввода перед запросом, мс. */
const DEBOUNCE_MS = 250
/** Предел длины строки поиска по контракту (`q`, maxLength 64). */
export const SEARCH_MAX = 64

export type UserSearchStatus = 'loading' | 'ready' | 'error'

export interface UserSearch {
  /** Загруженные пользователи (кроме меня), по имени. */
  items: S['User'][]
  /** Первая страница: грузится, готова или ошибка. */
  status: UserSearchStatus
  error: unknown
  /** Строка, по которой показаны результаты (после обрезки и паузы). */
  query: string
  /** Есть ли ещё страницы. */
  hasMore: boolean
  loadingMore: boolean
  moreError: unknown
  loadMore(): void
  /** Повторить: первую страницу при ошибке или следующую при ошибке подгрузки. */
  retry(): void
}

function normalize(raw: string): string {
  return Array.from(raw.trim()).slice(0, SEARCH_MAX).join('')
}

/**
 * Поиск пользователей (`GET /api/users`) с паузой после ввода и постраничной подгрузкой.
 * Смена строки отменяет прежние запросы. Пока `enabled` ложно, ничего не грузит.
 */
export function useUserSearch(rawQuery: string, enabled: boolean): UserSearch {
  const query = normalize(rawQuery)
  const [debounced, setDebounced] = useState(query)
  const [attempt, setAttempt] = useState(0)
  const [state, setState] = useState<{
    key: string
    items: S['User'][]
    status: UserSearchStatus
    error: unknown
    hasMore: boolean
    loadingMore: boolean
    moreError: unknown
  }>({
    key: '',
    items: [],
    status: 'loading',
    error: null,
    hasMore: false,
    loadingMore: false,
    moreError: null,
  })
  const pagerRef = useRef<Pager<S['User']> | null>(null)
  const controllerRef = useRef<AbortController | null>(null)

  useEffect(() => {
    if (query === debounced) return
    const timer = window.setTimeout(() => setDebounced(query), DEBOUNCE_MS)
    return () => window.clearTimeout(timer)
  }, [query, debounced])

  const key = `${debounced}\u0000${attempt}`

  useEffect(() => {
    if (!enabled) return
    const controller = new AbortController()
    controllerRef.current = controller
    const q = debounced || undefined
    const pager = makePager((cursor, signal) => api.users.search({ q, cursor }, { signal }))
    pagerRef.current = pager
    pager.next(controller.signal).then(
      (items) =>
        setState({
          key,
          items,
          status: 'ready',
          error: null,
          hasMore: !pager.done,
          loadingMore: false,
          moreError: null,
        }),
      (e: unknown) => {
        if (isAborted(e)) return
        setState((prev) => ({ ...prev, key, items: [], status: 'error', error: e }))
      },
    )
    return () => {
      controller.abort()
      pager.reset()
    }
  }, [enabled, debounced, key])

  const loadingMore = state.loadingMore
  const canLoadMore = state.status === 'ready' && state.hasMore && !loadingMore
  const loadMore = useCallback(() => {
    const pager = pagerRef.current
    const controller = controllerRef.current
    if (!canLoadMore || !pager || !controller) return
    const forKey = key
    setState((prev) => ({ ...prev, loadingMore: true, moreError: null }))
    pager.next(controller.signal).then(
      (items) =>
        setState((prev) =>
          prev.key !== forKey
            ? prev
            : {
                ...prev,
                items: mergeUsers(prev.items, items),
                hasMore: !pager.done,
                loadingMore: false,
              },
        ),
      (e: unknown) => {
        if (isAborted(e)) return
        setState((prev) =>
          prev.key !== forKey ? prev : { ...prev, loadingMore: false, moreError: e },
        )
      },
    )
  }, [canLoadMore, key])

  const retry = useCallback(() => {
    if (state.status === 'error') setAttempt((n) => n + 1)
    else if (state.moreError) loadMore()
  }, [state.status, state.moreError, loadMore])

  // Пока ждём паузу после ввода — уже показываем загрузку, а не старые результаты.
  const pending = query !== debounced || state.key !== key
  return {
    items: state.items,
    status: pending ? 'loading' : state.status,
    error: state.error,
    query: debounced,
    hasMore: state.hasMore,
    loadingMore,
    moreError: state.moreError,
    loadMore,
    retry,
  }
}

function mergeUsers(current: S['User'][], incoming: S['User'][]): S['User'][] {
  const seen = new Set(current.map((u) => u.id))
  return [...current, ...incoming.filter((u) => !seen.has(u.id))]
}
