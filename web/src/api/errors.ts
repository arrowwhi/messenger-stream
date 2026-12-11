// Ошибки клиента API. Сервер отвечает `{"error": {"code", "message", "fields"?, "retry_after"?}}`
// (схема ErrorBody); сбои до ответа сервера получают свои коды.

import type { S } from './contract'

/**
 * Код ошибки: коды контракта (`ErrorCode`) плюс клиентские:
 * `network` — запрос не дошёл (нет сети, сервер недоступен);
 * `aborted` — запрос отменён через AbortSignal;
 * `timeout` — сервер не ответил за отведённое время (запрос оборван клиентом);
 * `http_error` — ответ не в формате контракта (не JSON, неизвестная форма).
 */
export type ApiErrorCode = S['ErrorCode'] | 'network' | 'aborted' | 'timeout' | 'http_error'

export type FieldErrors = Partial<Record<string, S['FieldErrorCode']>>

export class ApiError extends Error {
  /** HTTP-статус; 0 — ответа не было (`network`, `aborted`, `timeout`). */
  readonly status: number
  readonly code: ApiErrorCode
  /** Ошибки по полям запроса (`validation_failed`, `login_taken`). */
  readonly fields?: FieldErrors
  /** Через сколько секунд можно повторить (429): из тела или заголовка `Retry-After`. */
  readonly retryAfter?: number

  constructor(
    status: number,
    code: ApiErrorCode,
    message: string,
    extra: { fields?: FieldErrors; retryAfter?: number } = {},
  ) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    if (extra.fields) this.fields = extra.fields
    if (extra.retryAfter !== undefined) this.retryAfter = extra.retryAfter
  }
}

/** Ошибка API; с `code` — ещё и с этим кодом. */
export function isApiError(e: unknown, code?: ApiErrorCode): e is ApiError {
  return e instanceof ApiError && (code === undefined || e.code === code)
}

/** Запрос отменён (AbortSignal) — обычно такую ошибку просто игнорируют. */
export function isAborted(e: unknown): boolean {
  return isApiError(e, 'aborted')
}

/** Ошибки по полям для формы; пусто, если это не ошибка API или полей нет. */
export function fieldErrors(e: unknown): FieldErrors {
  return isApiError(e) && e.fields ? e.fields : {}
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

/** `Retry-After` в секундах: число или HTTP-дата. */
function parseRetryAfter(header: string | null): number | undefined {
  if (!header) return undefined
  const seconds = Number(header)
  if (Number.isFinite(seconds) && seconds >= 0) return seconds
  const date = Date.parse(header)
  if (Number.isNaN(date)) return undefined
  return Math.max(0, Math.ceil((date - Date.now()) / 1000))
}

/** Разбирает тело ответа с ошибкой. Неизвестный код сервера сохраняется как есть. */
export function errorFromResponse(status: number, body: unknown, headers: Headers): ApiError {
  const retryHeader = parseRetryAfter(headers.get('Retry-After'))
  const error = isRecord(body) ? body.error : undefined
  if (!isRecord(error) || typeof error.code !== 'string') {
    return new ApiError(status, 'http_error', `Сервер ответил ${status}`, {
      retryAfter: retryHeader,
    })
  }
  const fields = isRecord(error.fields) ? (error.fields as FieldErrors) : undefined
  const retryAfter = typeof error.retry_after === 'number' ? error.retry_after : retryHeader
  // Единственное место, где строка сервера становится кодом: незнакомый код (более новый
  // сервер) не роняет клиент, а сравнивается с известными как обычная строка.
  const code = error.code as ApiErrorCode
  const message = typeof error.message === 'string' ? error.message : `Сервер ответил ${status}`
  return new ApiError(status, code, message, { fields, retryAfter })
}
