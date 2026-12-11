// Кэш имён пользователей: профили по id для превью «Маша: …», имён авторов в ленте и
// текстов системных сообщений. Недостающие профили догружаются пакетно через
// `GET /api/users?ids=…` (до 100 id за запрос).

import { useEffect } from 'react'
import { create } from 'zustand'
import { api, isAborted, type S } from '@/api'

/** Сколько id сервер принимает в одном `ids` (контракт searchUsers). */
const IDS_PER_REQUEST = 100

interface UsersState {
  byId: Record<number, S['User']>
}

export const useUsersStore = create<UsersState>()(() => ({ byId: {} }))

/** Id, собранные за текущий тик и ещё не запрошенные. */
const queued = new Set<number>()
/** Id, запрос которых уже идёт. */
const inFlight = new Set<number>()
let flushScheduled = false
/** Поколение кэша: ответ, начатый до resetUsers(), отбрасывается. */
let generation = 0

/** Положить профили в кэш (например, `chat.peer` или текущего пользователя). */
export function putUsers(users: readonly (S['User'] | null | undefined)[]): void {
  const fresh = users.filter((u): u is S['User'] => {
    if (!u) return false
    const known = useUsersStore.getState().byId[u.id]
    return !known || known.name !== u.name || known.login !== u.login
  })
  if (fresh.length === 0) return
  useUsersStore.setState((state) => {
    const byId = { ...state.byId }
    for (const u of fresh) byId[u.id] = { id: u.id, login: u.login, name: u.name }
    return { byId }
  })
}

function flush(): void {
  flushScheduled = false
  const ids = [...queued]
  queued.clear()
  const startedIn = generation
  for (let i = 0; i < ids.length; i += IDS_PER_REQUEST) {
    const batch = ids.slice(i, i + IDS_PER_REQUEST)
    for (const id of batch) inFlight.add(id)
    api.users
      .search({ ids: batch })
      .then((page) => {
        if (startedIn === generation) putUsers(page.items)
      })
      .catch((err: unknown) => {
        if (!isAborted(err)) console.warn('[users] failed to load profiles', err)
      })
      .finally(() => {
        if (startedIn !== generation) return
        for (const id of batch) inFlight.delete(id)
      })
  }
}

/**
 * Догрузить профили, которых нет в кэше. Вызовы одного тика объединяются в один запрос;
 * уже загруженные и загружаемые id не запрашиваются повторно. Неудача не повторяется
 * сама — следующий вызов с тем же id спросит снова.
 */
export function ensureUsers(ids: Iterable<number>): void {
  const { byId } = useUsersStore.getState()
  for (const id of ids) {
    if (!Number.isInteger(id) || id < 1) continue
    if (byId[id] || inFlight.has(id) || queued.has(id)) continue
    queued.add(id)
  }
  if (queued.size === 0 || flushScheduled) return
  flushScheduled = true
  queueMicrotask(flush)
}

/** Профиль из кэша без подписки. */
export function getUser(id: number): S['User'] | undefined {
  return useUsersStore.getState().byId[id]
}

/** Имя пользователя; undefined — ещё не загружено (загрузка начнётся сама). */
export function useUserName(id: number | null | undefined): string | undefined {
  const name = useUsersStore((s) => (id == null ? undefined : s.byId[id]?.name))
  useEffect(() => {
    if (id != null && name === undefined) ensureUsers([id])
  }, [id, name])
  return name
}

/** Очистить кэш (выход из аккаунта). */
export function resetUsers(): void {
  generation++
  queued.clear()
  inFlight.clear()
  useUsersStore.setState({ byId: {} })
}

/** Ключ цвета аватара пользователя (shared/lib/avatarColor). */
export function userColorKey(id: number): string {
  return `u${id}`
}
