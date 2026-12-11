// Когда предлагать включить уведомления (DESIGN.md C3): разрешение ещё не спрашивали,
// баннер не закрывали и пользователь уже отправил сообщение в этой вкладке — значит,
// пользуется перепиской и просьба уместна.

import { useSyncExternalStore } from 'react'
import { useConversationStore } from '@/entities/message'

export const PROMPT_DISMISSED_KEY = 'stream.notifications.prompt-dismissed'

const listeners = new Set<() => void>()
const emit = () => listeners.forEach((fn) => fn())

function readDismissed(): boolean {
  try {
    return localStorage.getItem(PROMPT_DISMISSED_KEY) === '1'
  } catch {
    return false
  }
}

let dismissed = typeof window === 'undefined' ? false : readDismissed()
let sentInThisTab = false

function pendingCount(pending: Record<number, unknown[]>): number {
  let n = 0
  for (const list of Object.values(pending)) n += list.length
  return n
}

// Своё сообщение появляется в сторе окна неотправленным (`addPending`) — это и есть
// «отправил». Подписка одна на вкладку; после первого срабатывания снимается.
const unsubscribe = useConversationStore.subscribe((next, prev) => {
  if (next.pending === prev.pending) return
  if (pendingCount(next.pending) <= pendingCount(prev.pending)) return
  sentInThisTab = true
  unsubscribe()
  emit()
})

/** Закрыть баннер крестиком — больше не показывать в этом браузере. */
export function dismissPrompt(): void {
  dismissed = true
  try {
    localStorage.setItem(PROMPT_DISMISSED_KEY, '1')
  } catch {
    // Не сохранится между перезагрузками — в этой вкладке баннер всё равно скрыт.
  }
  emit()
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

/** Подходящий момент для баннера: отправил сообщение и баннер не закрывали. */
export function usePromptMoment(): boolean {
  return useSyncExternalStore(
    subscribe,
    () => sentInThisTab && !dismissed,
    () => false,
  )
}
