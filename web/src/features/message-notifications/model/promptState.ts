// Когда предлагать включить уведомления (DESIGN.md C3: над списком чатов при первом
// входе): разрешение ещё не спрашивали и баннер не закрывали. Само разрешение
// запрашивается только по нажатию «Включить».

import { useSyncExternalStore } from 'react'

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

/** Баннер ещё не закрывали в этом браузере. */
export function usePromptAllowed(): boolean {
  return useSyncExternalStore(
    subscribe,
    () => !dismissed,
    () => false,
  )
}
