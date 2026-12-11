// Гостевая сессия во вкладке. Контракт (`GuestSession.guest_token`): секрет гостя хранить
// только в памяти вкладки — здесь это sessionStorage (переживает перезагрузку вкладки, но
// не попадает в другие вкладки и пропадает с закрытием). Никогда не localStorage, cookie,
// URL или логи.

import type { StoredGuestSession } from './types'

const PREFIX = 'stream.guest.'

/** Хранилище гостевых сессий по токену ссылки. */
export interface GuestSessionStorage {
  load(linkToken: string): StoredGuestSession | null
  save(linkToken: string, session: StoredGuestSession): void
  clear(linkToken: string): void
}

type StorageLike = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

function isSession(v: unknown): v is StoredGuestSession {
  if (typeof v !== 'object' || v === null) return false
  const s = v as Partial<StoredGuestSession>
  return (
    typeof s.guestToken === 'string' &&
    s.guestToken !== '' &&
    typeof s.callId === 'string' &&
    typeof s.chatTitle === 'string' &&
    typeof s.peer === 'object' &&
    s.peer !== null &&
    typeof s.peer.peer_id === 'string' &&
    Array.isArray(s.participants)
  )
}

/** Хранилище поверх Storage (по умолчанию — sessionStorage вкладки). */
export function createGuestSessionStorage(
  storage: StorageLike | null = defaultStorage(),
): GuestSessionStorage {
  // Без sessionStorage (запрещён настройками браузера) сессия живёт в памяти модуля:
  // перезагрузка вкладки попросит имя заново.
  const memory = new Map<string, StoredGuestSession>()
  return {
    load(linkToken) {
      const key = PREFIX + linkToken
      if (!storage) return memory.get(key) ?? null
      try {
        const raw = storage.getItem(key)
        if (!raw) return null
        const parsed: unknown = JSON.parse(raw)
        if (isSession(parsed)) return parsed
        storage.removeItem(key)
        return null
      } catch {
        return null
      }
    },
    save(linkToken, session) {
      const key = PREFIX + linkToken
      if (!storage) {
        memory.set(key, session)
        return
      }
      try {
        storage.setItem(key, JSON.stringify(session))
      } catch {
        memory.set(key, session)
      }
    },
    clear(linkToken) {
      const key = PREFIX + linkToken
      memory.delete(key)
      try {
        storage?.removeItem(key)
      } catch {
        // Хранилище недоступно — удалять нечего.
      }
    },
  }
}

function defaultStorage(): StorageLike | null {
  try {
    return typeof sessionStorage === 'undefined' ? null : sessionStorage
  } catch {
    return null
  }
}
