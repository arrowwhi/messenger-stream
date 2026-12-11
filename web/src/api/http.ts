// Ядро клиента API. Адреса относительные: в проде фронтенд отдаёт сам Go-сервис,
// в разработке запросы проксирует Vite. Cookie сессии уходит сама (тот же origin).
//
// Транспорт подменяется через setTransport (подставной сервер в `npm run dev:mock`);
// сам этот модуль о подставном сервере ничего не знает.

import { ROUTES } from './contract'
import type { CallArgs, Op, Result } from './contract'
import { ApiError, errorFromResponse } from './errors'

export { ApiError, isAborted, isApiError, fieldErrors } from './errors'
export type { ApiErrorCode, FieldErrors } from './errors'

export interface RequestOptions {
  /** Отмена запроса: отменённый запрос завершается ApiError с кодом `aborted`. */
  signal?: AbortSignal
  /** Токен гостя: уходит в `Authorization: Bearer`, 401 по нему не сбрасывает сессию. */
  guestToken?: string
  /**
   * Сколько ждать ответа целиком (заголовки и тело), мс; по умолчанию
   * DEFAULT_TIMEOUT_MS. Истёкший таймаут — ApiError с кодом `network` (withRetry его
   * повторяет); 0 — без таймаута.
   */
  timeoutMs?: number
}

/**
 * Таймаут запроса по умолчанию, мс. Без него запрос к зависшему серверу не завершается
 * никогда, а очередь отправки сообщений чата стоит за ним в «отправляется».
 */
export const DEFAULT_TIMEOUT_MS = 15_000

let transport: typeof fetch | null = null

/** Подменяет fetch (подставной сервер); null — вернуть настоящий. */
export function setTransport(fn: typeof fetch | null): void {
  transport = fn
}

function send(input: string, init: RequestInit): Promise<Response> {
  return transport ? transport(input, init) : fetch(input, init)
}

/** Сведения о запросе, получившем 401. */
export interface UnauthorizedInfo {
  /** Номер запроса: монотонный счётчик, назначается при старте `call` (см. lastRequestSeq). */
  requestSeq: number
}

type UnauthorizedListener = (info: UnauthorizedInfo) => void

const unauthorizedListeners = new Set<UnauthorizedListener>()

// Номер последнего начатого запроса `call`.
let requestSeq = 0

/**
 * Номер последнего начатого запроса. Запомнив его в момент входа, можно отличить 401 от
 * запроса, стартовавшего ещё без сессии (`info.requestSeq <= отметка`), от настоящей
 * потери сессии.
 */
export function lastRequestSeq(): number {
  return requestSeq
}

/**
 * Подписка на потерю сессии: любой ответ 401 `unauthorized` (кроме запросов гостя).
 * `invalid_credentials` при входе подписчиков не вызывает. Слушатель получает номер
 * запроса (аргумент можно не принимать). Возвращает отписку.
 */
export function onUnauthorized(fn: UnauthorizedListener): () => void {
  unauthorizedListeners.add(fn)
  return () => {
    unauthorizedListeners.delete(fn)
  }
}

function notifyUnauthorized(info: UnauthorizedInfo): void {
  for (const fn of [...unauthorizedListeners]) {
    try {
      fn(info)
    } catch (err) {
      console.error('onUnauthorized listener failed', err)
    }
  }
}

/** Подставляет параметры пути: `/api/chats/{chat_id}` → `/api/chats/10`. */
function buildPath(template: string, params: Record<string, unknown> | undefined): string {
  return template.replace(/\{(\w+)\}/g, (_, name: string) => {
    const value = params?.[name]
    if (value === undefined || value === null) {
      throw new Error(`Не передан параметр пути ${name} для ${template}`)
    }
    return encodeURIComponent(String(value))
  })
}

/**
 * Строка запроса. `undefined` и `null` пропускаются. Массивы — через запятую: в контракте
 * все параметры-массивы (сейчас только `ids` у searchUsers) описаны как
 * `style: form, explode: false`.
 */
function buildQuery(query: Record<string, unknown> | undefined): string {
  if (!query) return ''
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null) continue
    params.append(key, Array.isArray(value) ? value.map(String).join(',') : String(value))
  }
  const s = params.toString()
  return s ? `?${s}` : ''
}

function isAbortError(err: unknown, signal: AbortSignal | undefined): boolean {
  return signal?.aborted === true || (err instanceof DOMException && err.name === 'AbortError')
}

/**
 * Сигнал запроса: внешний `signal` плюс таймаут. Свой контроллер с setTimeout, а не
 * `AbortSignal.timeout` + `AbortSignal.any`: так таймер снимается сразу после ответа,
 * подписка на внешний сигнал не копится, а тесты управляют временем подставными таймерами.
 * `timedOut()` отличает срабатывание таймаута от отмены снаружи.
 */
function withTimeout(
  signal: AbortSignal | undefined,
  timeoutMs: number,
): { signal: AbortSignal | undefined; timedOut: () => boolean; dispose: () => void } {
  if (!(timeoutMs > 0) || !Number.isFinite(timeoutMs)) {
    return { signal, timedOut: () => false, dispose: () => undefined }
  }
  const controller = new AbortController()
  let fired = false
  const onAbort = () => controller.abort(signal?.reason)
  const timer = setTimeout(() => {
    fired = true
    controller.abort(new DOMException('Сервер не ответил вовремя', 'TimeoutError'))
  }, timeoutMs)
  if (signal?.aborted) onAbort()
  else signal?.addEventListener('abort', onAbort, { once: true })
  return {
    signal: controller.signal,
    timedOut: () => fired,
    dispose: () => {
      clearTimeout(timer)
      signal?.removeEventListener('abort', onAbort)
    },
  }
}

/**
 * Вызов операции контракта по имени. Путь и метод берутся из ROUTES, типы аргументов
 * и результата — из generated/rest.ts. Ошибки — только ApiError: ответы сервера с
 * ошибкой, `network` (в том числе истёкший таймаут), `aborted`, `http_error`.
 */
export async function call<K extends Op>(
  op: K,
  args: CallArgs<K>,
  opts: RequestOptions = {},
): Promise<Result<K>> {
  const seq = ++requestSeq
  const route: { method: string; path: string } = ROUTES[op]
  const { path, query, body } = args as {
    path?: Record<string, unknown>
    query?: Record<string, unknown>
    body?: unknown
  }
  const url = buildPath(route.path, path) + buildQuery(query)

  const headers = new Headers({ Accept: 'application/json' })
  if (body !== undefined) headers.set('Content-Type', 'application/json')
  if (opts.guestToken) headers.set('Authorization', `Bearer ${opts.guestToken}`)

  const { signal } = opts
  const deadline = withTimeout(signal, opts.timeoutMs ?? DEFAULT_TIMEOUT_MS)
  let response: Response
  let text: string
  try {
    response = await send(url, {
      method: route.method.toUpperCase(),
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: 'same-origin',
      signal: deadline.signal,
    })
    text = await response.text()
  } catch (err) {
    // Отмена снаружи важнее таймаута: экран ушёл — ошибку не показывают и не повторяют.
    if (signal?.aborted) throw new ApiError(0, 'aborted', 'Запрос отменён')
    if (deadline.timedOut()) throw new ApiError(0, 'network', 'Сервер не отвечает')
    if (isAbortError(err, signal)) throw new ApiError(0, 'aborted', 'Запрос отменён')
    throw new ApiError(0, 'network', 'Нет связи с сервером')
  } finally {
    deadline.dispose()
  }

  let parsed: unknown = undefined
  let parseFailed = false
  if (text !== '') {
    try {
      parsed = JSON.parse(text)
    } catch {
      parseFailed = true
    }
  }

  if (!response.ok) {
    const error = errorFromResponse(response.status, parsed, response.headers)
    if (error.code === 'unauthorized' && !opts.guestToken) notifyUnauthorized({ requestSeq: seq })
    throw error
  }

  if (response.status === 204) return undefined as Result<K>
  if (text === '' || parseFailed) {
    throw new ApiError(response.status, 'http_error', 'Ответ сервера не в формате JSON')
  }
  return parsed as Result<K>
}

/**
 * Низкоуровневый запрос по произвольному адресу вне контракта (`/ready`). Для операций
 * контракта — `call` или `api.*`. В отличие от `call`, отмену и сетевой сбой не
 * переводит в ApiError: их различает useServerStatus.
 */
export async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  headers.set('Accept', 'application/json')
  if (init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  const response = await send(path, { ...init, headers, credentials: 'same-origin' })
  const body: unknown = await response.json().catch(() => null)

  if (!response.ok) throw errorFromResponse(response.status, body, response.headers)
  return body as T
}

export interface Readiness {
  status: 'ok' | 'degraded' | 'fail'
}

/**
 * Готовность сервера: процесс жив и база доступна. /ready отвечает 503,
 * если база недоступна, — тогда здесь будет ApiError.
 */
export function fetchReadiness(signal?: AbortSignal): Promise<Readiness> {
  return request<Readiness>('/ready', { signal, cache: 'no-store' })
}
