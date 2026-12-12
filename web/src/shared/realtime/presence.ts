// Присутствие «в сети / был(а) в сети» (api/PROTOCOL.md §3.1). Сервер шлёт
// `presence.snapshot` сразу после `ready` (и при изменении круга видимости) — он целиком
// заменяет состояние; `presence.changed` обновляет одного пользователя. Пока соединения
// нет (сокет не открыт) и после выхода статусы неизвестны — состояние пустое.

import { useSyncExternalStore } from 'react'
import type { PresenceUser } from '@/api/generated/ws'
import { tapFrames, tapSourceStatus } from './realtime'

/** Статус пользователя: в сети или когда был в сети в последний раз (null — неизвестно). */
export interface Presence {
  online: boolean
  lastSeenAt: string | null
}

let presence = new Map<number, Presence>()
let version = 0
const listeners = new Set<() => void>()
/** Текущий пользователь из `ready.user_id`: себя не считаем в «N в сети». */
let meId: number | null = null

function emit(): void {
  version++
  for (const fn of [...listeners]) fn()
}

function toPresence(u: PresenceUser): Presence {
  return { online: u.online, lastSeenAt: u.online ? null : u.last_seen_at }
}

function applySnapshot(users: PresenceUser[]): void {
  presence = new Map(users.map((u) => [u.user_id, toPresence(u)]))
  emit()
}

function applyChanged(u: PresenceUser): void {
  const next = new Map(presence)
  next.set(u.user_id, toPresence(u))
  presence = next
  emit()
}

function clearAll(): void {
  if (presence.size === 0) return
  presence = new Map()
  emit()
}

tapFrames((frame) => {
  switch (frame.type) {
    case 'ready':
      meId = frame.payload.user_id
      break
    case 'presence.snapshot':
      applySnapshot(frame.payload.users)
      break
    case 'presence.changed':
      applyChanged(frame.payload)
      break
  }
}, resetPresence)

// Сокет разорван (повтор, новое подключение до `ready`) — статусы устарели; свежий снимок
// придёт после следующего `ready`. Событие браузера `offline` статусы не сбрасывает:
// открытое соединение его переживает (клиент лишь проверяет его пингом).
tapSourceStatus((status) => {
  if (status !== 'online') clearAll()
})

/** Сбросить присутствие и текущего пользователя (выход из сессии, отключение источника). */
export function resetPresence(): void {
  meId = null
  clearAll()
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

/** Статус пользователя; null — неизвестен (нет общего чата или нет соединения). */
export function getPresence(userId: number): Presence | null {
  return presence.get(userId) ?? null
}

/** Хук: статус пользователя; null — неизвестен. */
export function usePresence(userId: number | null | undefined): Presence | null {
  return useSyncExternalStore(subscribe, () =>
    userId == null ? null : (presence.get(userId) ?? null),
  )
}

/** Сколько из перечисленных сейчас в сети (себя не считаем). */
export function countOnline(ids: readonly number[]): number {
  let n = 0
  for (const id of ids) if (id !== meId && presence.get(id)?.online) n++
  return n
}

/** Хук: сколько из перечисленных в сети, без себя. */
export function useOnlineCount(ids: readonly number[] | null | undefined): number {
  // Версия стора — снимок для useSyncExternalStore; счёт — по текущему состоянию.
  useSyncExternalStore(subscribe, () => version)
  return ids ? countOnline(ids) : 0
}
