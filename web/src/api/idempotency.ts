// Идемпотентность и повторы.
//
// Повторять можно только идемпотентные вызовы: GET, PUT, DELETE и отправку сообщения
// с тем же `client_id`. Поэтому `client_id` создаётся ДО withRetry и не меняется между
// попытками — иначе повтор после потерянного ответа создаст дубль:
//
//   const clientId = createClientId()
//   const message = await withRetry(() => api.messages.send(chatId, { text, client_id: clientId }))

import { ApiError, isApiError } from './errors'

/** UUID v4 для `client_id`. */
export function createClientId(): string {
  // randomUUID есть только в защищённом контексте (https, localhost); иначе — вручную.
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  const b = crypto.getRandomValues(new Uint8Array(16))
  b[6] = (b[6]! & 0x0f) | 0x40
  b[8] = (b[8]! & 0x3f) | 0x80
  const hex = Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

export interface RetryOptions {
  /** Сколько повторов после первой попытки; по умолчанию 3. */
  retries?: number
  /** Отмена ожидания между попытками (саму попытку отменяет сигнал, переданный в fn). */
  signal?: AbortSignal
  /** Первая пауза, мс; дальше удваивается. По умолчанию 500. */
  baseDelayMs?: number
}

/**
 * Стоит ли повторять: нет связи, таймаут, ошибка сервера (5xx) или лимит частоты (429).
 * Таймаут — как сетевой сбой: ответ мог потеряться, а повторяются только идемпотентные вызовы.
 */
function isRetryable(e: unknown): e is ApiError {
  return (
    isApiError(e) &&
    (e.code === 'network' || e.code === 'timeout' || e.status >= 500 || e.status === 429)
  )
}

function sleep(ms: number, signal: AbortSignal | undefined): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new ApiError(0, 'aborted', 'Запрос отменён'))
      return
    }
    const onAbort = () => {
      clearTimeout(timer)
      reject(new ApiError(0, 'aborted', 'Запрос отменён'))
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}

/**
 * Выполняет fn и повторяет при `network`, `timeout`, 5xx и 429 с экспоненциальной паузой
 * (у 429 — не меньше `retryAfter`). Остальные ошибки и отмена пробрасываются сразу.
 * `attempt` — номер попытки с нуля.
 */
export async function withRetry<T>(
  fn: (attempt: number) => Promise<T>,
  opts: RetryOptions = {},
): Promise<T> {
  const { retries = 3, signal, baseDelayMs = 500 } = opts
  for (let attempt = 0; ; attempt++) {
    try {
      return await fn(attempt)
    } catch (e) {
      if (attempt >= retries || !isRetryable(e) || signal?.aborted) throw e
      const backoff = baseDelayMs * 2 ** attempt * (0.75 + Math.random() * 0.5)
      const delay = Math.max(backoff, (e.retryAfter ?? 0) * 1000)
      await sleep(delay, signal)
    }
  }
}
