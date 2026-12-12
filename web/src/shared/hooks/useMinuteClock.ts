// Общие «минутные часы» для подписей, зависящих от текущего времени («был(а) в сети
// 5 минут назад»). Один таймер на всё приложение, и тикает он, только пока смонтирован
// хотя бы один подписчик.

import { useSyncExternalStore } from 'react'

const MINUTE_MS = 60 * 1000

const listeners = new Set<() => void>()
let timer: ReturnType<typeof setInterval> | null = null
let now = Date.now()

function tick(): void {
  now = Date.now()
  for (const fn of [...listeners]) fn()
}

/**
 * Пока таймер стоит, модульное `now` устаревает (последний тик мог быть давно). Освежаем
 * его до первого рендера; порог в секунду держит снимок стабильным между соседними
 * вызовами getSnapshot (React сверяет их и при расхождении зациклил бы рендер).
 */
const STALE_MS = 1000

function refreshIfStale(): void {
  const t = Date.now()
  if (t - now >= STALE_MS || t < now) now = t
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn)
  if (timer === null) {
    refreshIfStale()
    timer = setInterval(tick, MINUTE_MS)
  }
  return () => {
    listeners.delete(fn)
    if (listeners.size === 0 && timer !== null) {
      clearInterval(timer)
      timer = null
    }
  }
}

function getNow(): number {
  if (timer === null) refreshIfStale()
  return now
}

function subscribeNone(): () => void {
  return () => undefined
}

function getZero(): number {
  return 0
}

/**
 * Текущее время (мс), обновляется раз в минуту, пока компонент смонтирован.
 * `enabled = false` — часы не нужны (например, строка списка без подписи «был(а) в
 * сети»): подписки нет, возвращается 0 и компонент по таймеру не перерисовывается.
 */
export function useMinuteClock(enabled = true): number {
  return useSyncExternalStore(enabled ? subscribe : subscribeNone, enabled ? getNow : getZero)
}

/** Для тестов: есть ли живой таймер. */
export function minuteClockRunning(): boolean {
  return timer !== null
}
