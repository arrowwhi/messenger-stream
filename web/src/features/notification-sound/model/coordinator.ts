// Звук в нескольких вкладках: играет одна, а не все сразу.
//
// Ведущая вкладка — та, что держит Web Lock `stream.sound.leader` (замок держится, пока
// вкладка жива и звук кому-то нужен; закрыли — замок переходит следующей). Сообщения:
// вкладка в фокусе решает сама по правилу и сразу шлёт в BroadcastChannel `stream.sound`
// отметку «сообщение N обработано» (сыграла она или нет). Ведущая не сфокусированная
// вкладка ждёт ~200 мс и играет, только если отметки по этому сообщению не было и правило
// разрешает; остальные молчат. Рингтон играет только ведущая (`useIsSoundLeader`).
//
// Нет BroadcastChannel или Web Locks — каждая вкладка играет сама по правилу; без Web Locks
// каждая вкладка считается ведущей.

import { useEffect, useSyncExternalStore } from 'react'

export const LEADER_LOCK = 'stream.sound.leader'
export const SOUND_CHANNEL = 'stream.sound'
/** Сколько ведущая ждёт отметку от вкладки в фокусе, мс. */
export const HANDLED_WAIT_MS = 200
/** Сколько помнить отметки, мс: сообщение может прийти в ведущую позже отметки. */
const HANDLED_TTL_MS = 10_000

/** Нужное от `navigator.locks`. */
export interface LocksLike {
  request(
    name: string,
    options: { signal?: AbortSignal },
    callback: () => Promise<void>,
  ): Promise<unknown>
}

/** Нужное от BroadcastChannel. */
export interface ChannelLike {
  postMessage(data: unknown): void
  addEventListener(type: 'message', listener: (event: MessageEvent) => void): void
  removeEventListener(type: 'message', listener: (event: MessageEvent) => void): void
  close(): void
}

export interface SoundCoordinatorDeps {
  locks: LocksLike | null
  createChannel: ((name: string) => ChannelLike) | null
  /** Вкладка видима и окно в фокусе. */
  isFocused: () => boolean
  onLeaderChange?: () => void
  delayMs?: number
}

export interface MessageSoundJob {
  messageId: number
  /** Правило звука; вызывается в момент решения. */
  decide: () => boolean
  play: () => void
}

export interface SoundCoordinator {
  isLeader(): boolean
  handleMessage(job: MessageSoundJob): void
  dispose(): void
}

interface HandledMark {
  type: 'handled'
  messageId: number
}

function isHandledMark(data: unknown): data is HandledMark {
  const mark = data as HandledMark | null
  return mark?.type === 'handled' && typeof mark.messageId === 'number'
}

export function createSoundCoordinator(deps: SoundCoordinatorDeps): SoundCoordinator {
  const delayMs = deps.delayMs ?? HANDLED_WAIT_MS
  const channel = deps.locks && deps.createChannel ? deps.createChannel(SOUND_CHANNEL) : null
  const coordinated = channel !== null

  let leader = deps.locks === null
  let disposed = false
  let releaseLock: (() => void) | null = null
  const abort = new AbortController()

  if (deps.locks) {
    deps.locks
      .request(LEADER_LOCK, { signal: abort.signal }, () => {
        if (disposed) return Promise.resolve()
        leader = true
        deps.onLeaderChange?.()
        return new Promise<void>((resolve) => {
          releaseLock = resolve
        })
      })
      .catch(() => {
        // Ожидание прервано (вкладке звук больше не нужен) — не ведущая.
      })
  }

  // Отметки «обработано»: id → когда забыть.
  const handled = new Map<number, number>()
  const timers = new Set<ReturnType<typeof setTimeout>>()

  function remember(messageId: number) {
    const now = Date.now()
    for (const [id, until] of handled) if (until <= now) handled.delete(id)
    handled.set(messageId, now + HANDLED_TTL_MS)
  }

  function onMessage(event: MessageEvent) {
    if (isHandledMark(event.data)) remember(event.data.messageId)
  }
  channel?.addEventListener('message', onMessage)

  return {
    isLeader: () => leader,

    handleMessage({ messageId, decide, play }) {
      if (disposed) return
      if (!coordinated) {
        if (decide()) play()
        return
      }
      if (deps.isFocused()) {
        try {
          channel.postMessage({ type: 'handled', messageId } satisfies HandledMark)
        } catch {
          // Канал закрыт — решаем сами, как обычно.
        }
        if (decide()) play()
        return
      }
      if (!leader) return
      const timer = setTimeout(() => {
        timers.delete(timer)
        if (disposed || handled.has(messageId)) return
        if (decide()) play()
      }, delayMs)
      timers.add(timer)
    },

    dispose() {
      if (disposed) return
      disposed = true
      for (const timer of timers) clearTimeout(timer)
      timers.clear()
      channel?.removeEventListener('message', onMessage)
      channel?.close()
      abort.abort()
      releaseLock?.()
      releaseLock = null
      if (leader && deps.locks) {
        leader = false
        deps.onLeaderChange?.()
      }
    },
  }
}

// --- Координатор вкладки: один на вкладку, пока он кому-то нужен ---

let current: SoundCoordinator | null = null
let users = 0
const leaderListeners = new Set<() => void>()

function notifyLeader() {
  for (const listener of [...leaderListeners]) listener()
}

function browserDeps(): SoundCoordinatorDeps {
  const locks =
    typeof navigator !== 'undefined' && navigator.locks
      ? (navigator.locks as unknown as LocksLike)
      : null
  const createChannel =
    typeof BroadcastChannel === 'function' ? (name: string) => new BroadcastChannel(name) : null
  return {
    locks,
    createChannel,
    isFocused: () => !document.hidden && document.hasFocus(),
    onLeaderChange: notifyLeader,
  }
}

/** Взять координатор вкладки; возвращает отпуск (последний отпуск отдаёт замок). */
export function acquireSoundCoordinator(): () => void {
  users += 1
  if (!current) {
    current = createSoundCoordinator(browserDeps())
    notifyLeader()
  }
  let released = false
  return () => {
    if (released) return
    released = true
    users -= 1
    if (users === 0 && current) {
      const coordinator = current
      current = null
      coordinator.dispose()
      notifyLeader()
    }
  }
}

/** Решить про звук сообщения с учётом других вкладок (координатор должен быть взят). */
export function handleMessageSound(job: MessageSoundJob): void {
  if (current) current.handleMessage(job)
  else if (job.decide()) job.play()
}

function subscribeLeader(listener: () => void): () => void {
  leaderListeners.add(listener)
  return () => leaderListeners.delete(listener)
}

function isSoundLeader(): boolean {
  return current?.isLeader() ?? false
}

/** Вкладка ведущая по звуку (держит координатор, пока компонент смонтирован). */
export function useIsSoundLeader(): boolean {
  useEffect(() => acquireSoundCoordinator(), [])
  return useSyncExternalStore(subscribeLeader, isSoundLeader)
}
