// Чистые правила переподключения: задержка повтора и реакция на код закрытия.
// Без таймеров и браузерных API — проверяются юнит-тестами (policy.test.ts).

import type { ClosedReason } from './types'

/** Первая задержка повтора, мс. */
export const RECONNECT_BASE_MS = 1_000
/** Потолок задержки повтора, мс. */
export const RECONNECT_CAP_MS = 30_000
/** После `4429` (слишком много команд) — не раньше чем через столько, мс. */
export const RATE_LIMITED_MIN_DELAY_MS = 10_000

/**
 * Задержка перед повтором номер `attempt` (с 1): экспонента 1, 2, 4, 8… с, не больше
 * 30 с, с джиттером — случайное значение в верхней половине интервала, чтобы вкладки
 * после рестарта сервера не приходили разом. `random` — [0, 1).
 */
export function reconnectDelay(attempt: number, random: number = Math.random()): number {
  const n = Math.max(1, Math.floor(attempt))
  const exp = Math.min(RECONNECT_CAP_MS, RECONNECT_BASE_MS * 2 ** (n - 1))
  const r = Math.min(Math.max(random, 0), 1)
  return Math.round(exp / 2 + (exp / 2) * r)
}

/** Что делать после закрытия соединения с кодом `code`. */
export type CloseAction =
  { kind: 'retry'; minDelayMs: number } | { kind: 'stop'; reason: ClosedReason }

/**
 * Коды закрытия (api/PROTOCOL.md, «Пульс и закрытие»):
 * - `4401` — нет сессии или неверный токен гостя: без повтора;
 * - `4409` — гостя вытеснило второе соединение: без повтора;
 * - `4429` — слишком много команд: повтор не раньше чем через 10 с;
 * - `4408` (гость не успел `guest.auth`) и прочие (1000 от сервера, 1001 рестарт,
 *   1006 обрыв, 1008, 1009, 1011…) — обычный повтор.
 */
export function closeAction(code: number): CloseAction {
  switch (code) {
    case 4401:
      return { kind: 'stop', reason: 'auth' }
    case 4409:
      return { kind: 'stop', reason: 'replaced' }
    case 4429:
      return { kind: 'retry', minDelayMs: RATE_LIMITED_MIN_DELAY_MS }
    default:
      return { kind: 'retry', minDelayMs: 0 }
  }
}
