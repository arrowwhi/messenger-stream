// Присутствие в подставном мире (api/PROTOCOL.md §3.1): статусы из seed, круг видимости —
// общая группа или личный чат с сообщениями. Сервер шлёт снимок после `ready` и при
// изменении круга видимости, сценарии панели — «собеседник вошёл / ушёл» (без паузы:
// сценарий изображает уже случившийся выход).

import type { PresenceUser } from '../../api/generated/ws'
import { seedPresence } from '../data/seed'
import { db } from '../db'

interface Status {
  online: boolean
  lastSeenAt: string | null
}

const MINUTE_MS = 60_000

function initial(): Map<number, Status> {
  const now = Date.now()
  const out = new Map<number, Status>()
  for (const u of db.users()) {
    const s = seedPresence[u.id]
    if (!s) out.set(u.id, { online: false, lastSeenAt: null })
    else if ('online' in s) out.set(u.id, { online: true, lastSeenAt: null })
    else {
      out.set(u.id, {
        online: false,
        lastSeenAt: new Date(now - s.minutesAgo * MINUTE_MS).toISOString(),
      })
    }
  }
  return out
}

let statuses: Map<number, Status> | null = null

function all(): Map<number, Status> {
  statuses ??= initial()
  return statuses
}

/** Соседи по чатам: участники групп и собеседники по личным чатам с сообщениями. */
export function contactsOf(viewerId: number): number[] {
  const ids = new Set<number>()
  for (const chat of db.chats(viewerId)) {
    if (chat.type === 'direct' && !chat.last_message) continue
    for (const id of db.memberIds(chat.id)) if (id !== viewerId) ids.add(id)
  }
  return [...ids].sort((a, b) => a - b)
}

export function presenceUser(userId: number): PresenceUser {
  const s = all().get(userId) ?? { online: false, lastSeenAt: null }
  return { user_id: userId, online: s.online, last_seen_at: s.online ? null : s.lastSeenAt }
}

/** Снимок для зрителя. */
export function snapshotFor(viewerId: number): PresenceUser[] {
  return contactsOf(viewerId).map(presenceUser)
}

/** Сменить статус; false — уже такой. */
export function setOnline(userId: number, online: boolean): boolean {
  const s = all().get(userId)
  if (s?.online === online) return false
  all().set(userId, { online, lastSeenAt: online ? null : new Date().toISOString() })
  return true
}

export function isOnline(userId: number): boolean {
  return all().get(userId)?.online ?? false
}

/** Сбросить к seed (сценарий смены данных). */
export function resetPresence(): void {
  statuses = null
}
