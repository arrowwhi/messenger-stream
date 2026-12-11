// Пагинация по контракту.
//
// Списки (`/users`, `/chats`, `/invites`) — `limit` и непрозрачный `cursor`, в ответе
// `next_cursor` (null — дальше пусто). История сообщений — по id: `before` | `after` |
// `around`, в ответе `items` по возрастанию id и признаки `has_more_before/after`.

import type { S } from './contract'

/** Страница списка с курсором: форма `ChatList`, `UserList`, `InviteList`. */
export interface CursorPage<T> {
  items: T[]
  next_cursor: S['NextCursor']
}

export type FetchPage<T> = (
  cursor: string | undefined,
  signal?: AbortSignal,
) => Promise<CursorPage<T>>

export interface Pager<T> {
  /** Следующая страница; после конца — пустой массив. Параллельный вызов получает тот же запрос. */
  next(signal?: AbortSignal): Promise<T[]>
  /** Страниц больше нет. */
  readonly done: boolean
  /** Начать сначала; ответ запроса, начатого до reset, отбрасывается. */
  reset(): void
}

/**
 * Постраничная загрузка списка:
 *
 *   const pager = makePager((cursor, signal) => api.chats.list({ cursor }, { signal }))
 *   const first = await pager.next(signal)
 */
export function makePager<T>(fetchPage: FetchPage<T>): Pager<T> {
  let cursor: string | undefined
  let done = false
  let inflight: Promise<T[]> | null = null
  let generation = 0

  return {
    get done() {
      return done
    },
    next(signal) {
      if (done) return Promise.resolve([])
      if (inflight) return inflight
      const gen = generation
      const p = fetchPage(cursor, signal)
        .then((page) => {
          if (gen !== generation) return []
          cursor = page.next_cursor ?? undefined
          done = page.next_cursor === null
          return page.items
        })
        .finally(() => {
          if (inflight === p) inflight = null
        })
      inflight = p
      return p
    },
    reset() {
      generation++
      cursor = undefined
      done = false
      inflight = null
    },
  }
}

/** Все страницы подряд (до `maxPages`, по умолчанию 50). */
export async function collectAll<T>(
  fetchPage: FetchPage<T>,
  opts: { signal?: AbortSignal; maxPages?: number } = {},
): Promise<T[]> {
  const { signal, maxPages = 50 } = opts
  const all: T[] = []
  let cursor: string | undefined
  for (let i = 0; i < maxPages; i++) {
    const page = await fetchPage(cursor, signal)
    all.push(...page.items)
    if (page.next_cursor === null) break
    cursor = page.next_cursor
  }
  return all
}

/** Края загруженной истории: что спросить дальше и достигнут ли конец. */
export interface HistoryEdges {
  /** Параметры «старше»: `{ before: минимальный id }`; null — начало переписки или пусто. */
  older: { before: number } | null
  /** Параметры «новее»: `{ after: максимальный id }`; null — загружено до конца или пусто. */
  newer: { after: number } | null
}

/**
 * Что запросить, чтобы продолжить историю. `items` — уже показанные сообщения (порядок
 * любой), `page` — признаки последнего ответа в нужную сторону (`MessagePage`):
 *
 *   const { older } = historyEdges(messages, { has_more_before, has_more_after })
 *   if (older) api.messages.list(chatId, { ...older, limit: 50 }, { signal })
 */
export function historyEdges(
  items: readonly { id: number }[],
  page: Pick<S['MessagePage'], 'has_more_before' | 'has_more_after'>,
): HistoryEdges {
  if (items.length === 0) return { older: null, newer: null }
  let min = Infinity
  let max = -Infinity
  for (const { id } of items) {
    if (id < min) min = id
    if (id > max) max = id
  }
  return {
    older: page.has_more_before ? { before: min } : null,
    newer: page.has_more_after ? { after: max } : null,
  }
}

/** Сливает два набора сообщений без дублей (по id; новое заменяет старое), по возрастанию id. */
export function mergeById<T extends { id: number }>(
  current: readonly T[],
  incoming: readonly T[],
): T[] {
  const byId = new Map<number, T>()
  for (const m of current) byId.set(m.id, m)
  for (const m of incoming) byId.set(m.id, m)
  return [...byId.values()].sort((a, b) => a.id - b.id)
}
