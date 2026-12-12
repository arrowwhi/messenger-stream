// Настройки уведомлений в браузере: желание пользователя (вкл/выкл), звук и состояние
// разрешения браузера. Хранилище вне React: настройки читает экран настроек (хук) и
// показ уведомлений (canNotify) без подписки.
//
// Желание и звук лежат в localStorage ('1' / '0'); без ключа уведомления включены (если
// браузер разрешил), звук включён. Разрешение перечитывается при возврате на вкладку
// (visibilitychange, focus) и по событию change у navigator.permissions, где оно есть;
// правки из другой вкладки приходят событием storage.

import { useSyncExternalStore } from 'react'

export type NotificationPermissionState = 'unsupported' | 'default' | 'granted' | 'denied'

export interface NotificationSettings {
  permission: NotificationPermissionState
  /** Желание пользователя и разрешение браузера `granted`. */
  enabled: boolean
  sound: boolean
  /** Включить или выключить; при включении и разрешении `default` браузер спросит разрешение. */
  setEnabled(next: boolean): Promise<void>
  setSound(next: boolean): void
}

const ENABLED_KEY = 'stream.notifications.enabled'
const SOUND_KEY = 'stream.notifications.sound'

interface Snapshot {
  permission: NotificationPermissionState
  wanted: boolean
  sound: boolean
}

function readPermission(): NotificationPermissionState {
  if (typeof window === 'undefined' || !('Notification' in window)) return 'unsupported'
  const permission = window.Notification.permission
  return permission === 'granted' || permission === 'denied' ? permission : 'default'
}

// Значения на случай недоступного localStorage: живут до перезагрузки вкладки.
const memory = new Map<string, boolean>()

/** Флаг из localStorage; без ключа — значение по умолчанию. */
function readFlag(key: string, fallback: boolean): boolean {
  try {
    const value = localStorage.getItem(key)
    if (value === '1') return true
    if (value === '0') return false
    return fallback
  } catch {
    // localStorage недоступен (приватный режим, запрет хранилища) — значение этой вкладки.
    return memory.get(key) ?? fallback
  }
}

function writeFlag(key: string, value: boolean) {
  memory.set(key, value)
  try {
    localStorage.setItem(key, value ? '1' : '0')
  } catch {
    // Не сохранится между перезагрузками, но в этой вкладке настройка действует.
  }
}

function read(): Snapshot {
  return {
    permission: readPermission(),
    wanted: readFlag(ENABLED_KEY, true),
    sound: readFlag(SOUND_KEY, true),
  }
}

let snapshot: Snapshot = read()
const listeners = new Set<() => void>()

/** Перечитать состояние; подписчиков будим, только если что-то изменилось. */
function refresh() {
  const next = read()
  if (
    next.permission === snapshot.permission &&
    next.wanted === snapshot.wanted &&
    next.sound === snapshot.sound
  ) {
    return
  }
  snapshot = next
  listeners.forEach((listener) => listener())
}

// --- Подписка на внешние изменения (только пока есть подписчики) ---

let permissionStatus: PermissionStatus | null = null
let detach: (() => void) | null = null

function onStorage(event: StorageEvent) {
  if (event.key === null || event.key === ENABLED_KEY || event.key === SOUND_KEY) refresh()
}

function onVisibility() {
  if (document.visibilityState === 'visible') refresh()
}

function attach() {
  window.addEventListener('storage', onStorage)
  window.addEventListener('focus', refresh)
  document.addEventListener('visibilitychange', onVisibility)

  let active = true
  // Не во всех браузерах есть имя 'notifications' у Permissions API — тогда хватит focus.
  navigator.permissions
    ?.query({ name: 'notifications' })
    .then((status) => {
      if (!active) return
      permissionStatus = status
      status.addEventListener('change', refresh)
    })
    .catch(() => {})

  detach = () => {
    active = false
    window.removeEventListener('storage', onStorage)
    window.removeEventListener('focus', refresh)
    document.removeEventListener('visibilitychange', onVisibility)
    permissionStatus?.removeEventListener('change', refresh)
    permissionStatus = null
  }
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  if (listeners.size === 1) {
    attach()
    refresh()
  }
  return () => {
    listeners.delete(listener)
    if (listeners.size === 0) {
      detach?.()
      detach = null
    }
  }
}

function getSnapshot(): Snapshot {
  return snapshot
}

// --- Действия ---

let requesting: Promise<void> | null = null

async function requestPermission(): Promise<void> {
  if (!requesting) {
    requesting = (async () => {
      try {
        await window.Notification.requestPermission()
      } catch {
        // Браузер отклонил запрос (например, не по жесту пользователя) — состояние перечитаем.
      } finally {
        requesting = null
        refresh()
      }
    })()
  }
  return requesting
}

async function setEnabled(next: boolean): Promise<void> {
  writeFlag(ENABLED_KEY, next)
  refresh()
  if (next && readPermission() === 'default') await requestPermission()
}

function setSound(next: boolean) {
  writeFlag(SOUND_KEY, next)
  refresh()
}

/** Можно показывать уведомление: пользователь не выключил и браузер разрешил. */
export function canNotify(): boolean {
  return readFlag(ENABLED_KEY, true) && readPermission() === 'granted'
}

/**
 * Можно играть звук уведомлений (сообщение, рингтон): переключатель «Звук» включён.
 * От разрешения браузера на уведомления не зависит.
 */
export function canPlaySound(): boolean {
  return readFlag(SOUND_KEY, true)
}

/** Настройки уведомлений с подпиской на изменения (в том числе из других вкладок). */
export function useNotificationSettings(): NotificationSettings {
  const { permission, wanted, sound } = useSyncExternalStore(subscribe, getSnapshot)
  return {
    permission,
    enabled: wanted && permission === 'granted',
    sound,
    setEnabled,
    setSound,
  }
}
