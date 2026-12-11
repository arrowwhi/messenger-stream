// Подставной транспорт: функция с сигнатурой fetch, которая отвечает на `/api/*`,
// `/ready` и `/healthz` из подставного мира. Остальные адреса уходят в настоящий fetch.
//
// Маршрут «метод + путь → операция» строится из ROUTES клиента — второй таблицы путей нет.
// В консоль — одна строка на запрос, без тел, паролей и текста сообщений.

import { ROUTES } from '../../api/contract'
import type { Op } from '../../api/contract'
import { isOffline, nextDelay, takeFailure } from '../controls'
import { db } from '../db'
import { handlers, httpError, MockHttpError, PUBLIC_OPS } from './handlers'
import type { MockRequest } from './handlers'

interface CompiledRoute {
  op: Op
  method: string
  re: RegExp
  names: string[]
}

const routes: CompiledRoute[] = (Object.keys(ROUTES) as Op[])
  .map((op) => {
    const { method, path } = ROUTES[op]
    const names: string[] = []
    const source = path
      .split(/(\{\w+\})/)
      .map((part) => {
        const m = /^\{(\w+)\}$/.exec(part)
        if (!m) return part.replace(/[.*+?^$()|[\]\\]/g, '\\$&')
        names.push(m[1]!)
        return '([^/]+)'
      })
      .join('')
    return { op, method: method.toUpperCase(), re: new RegExp(`^${source}$`), names }
  })
  // Сначала адреса без параметров: `/api/chats/direct` раньше `/api/chats/{chat_id}`.
  .sort((a, b) => a.names.length - b.names.length)

/** Параметры строки запроса, которые по контракту числа; `ids` — список через запятую. */
const NUMERIC_QUERY = new Set(['limit', 'before', 'after', 'around'])

function toInt(raw: string): number {
  if (!/^-?\d+$/.test(raw)) throw httpError('bad_request')
  return Number(raw)
}

function parsePath(route: CompiledRoute, match: RegExpExecArray): Record<string, unknown> {
  const params: Record<string, unknown> = {}
  route.names.forEach((name, i) => {
    let raw: string
    try {
      raw = decodeURIComponent(match[i + 1]!)
    } catch {
      // Битый %-escape — ошибка запроса, а не сервера.
      throw httpError('bad_request')
    }
    // Идентификаторы (`*_id`) в контракте — целые ≥ 1; код инвайта и токен — строки.
    if (name.endsWith('_id')) {
      const n = toInt(raw)
      if (n < 1) throw httpError('bad_request')
      params[name] = n
    } else {
      params[name] = raw
    }
  })
  return params
}

function parseQuery(search: URLSearchParams): Record<string, unknown> {
  const query: Record<string, unknown> = {}
  for (const [key, raw] of search) {
    if (key === 'ids') query.ids = raw.split(',').map(toInt)
    else if (NUMERIC_QUERY.has(key)) query[key] = toInt(raw)
    else query[key] = raw
  }
  return query
}

function json(status: number, body: unknown, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  })
}

function errorResponse(e: MockHttpError, extraHeaders: Record<string, string> = {}): Response {
  const error: Record<string, unknown> = { code: e.code, message: e.message }
  if (e.fields) error.fields = e.fields
  if (e.retryAfter !== undefined) error.retry_after = e.retryAfter
  const headers: Record<string, string> =
    e.retryAfter !== undefined ? { 'Retry-After': String(e.retryAfter) } : {}
  return json(e.status, { error }, { ...headers, ...extraHeaders })
}

function bearerOf(request: Request): string | null {
  const m = /^Bearer\s+(.+)$/i.exec(request.headers.get('Authorization') ?? '')
  return m ? m[1]!.trim() : null
}

async function handle(request: Request, url: URL): Promise<{ response: Response; op?: Op }> {
  const path = url.pathname
  if (path === '/ready' || path === '/healthz') {
    return { response: json(200, { status: 'ok' }) }
  }

  // Как в chi: из шаблонов, подходящих под путь, берутся самые точные (меньше
  // параметров), то есть `/api/chats/direct` не превращается в getChat с chat_id=direct.
  // Путь известен, а метода нет — 405; путь неизвестен — 404.
  const candidates = routes
    .map((r) => ({ r, m: r.re.exec(path) }))
    .filter((c): c is { r: CompiledRoute; m: RegExpExecArray } => c.m !== null)
  if (candidates.length === 0) return { response: errorResponse(httpError('not_found')) }
  const fewest = Math.min(...candidates.map((c) => c.r.names.length))
  const found = candidates.find((c) => c.r.names.length === fewest && c.r.method === request.method)
  if (!found) {
    const allowed = [
      ...new Set(candidates.filter((c) => c.r.names.length === fewest).map((c) => c.r.method)),
    ]
    const e = httpError('bad_request')
    return {
      response: errorResponse(new MockHttpError(405, e.code, 'Метод не поддерживается.'), {
        Allow: allowed.join(', '),
      }),
    }
  }
  const { r: route, m: match } = found
  const { op } = route

  try {
    const forced = takeFailure(op)
    if (forced) {
      const e = httpError(forced.code, undefined, forced.code === 'rate_limited' ? 5 : undefined)
      throw new MockHttpError(forced.status, e.code, e.message, undefined, e.retryAfter)
    }

    const userId = db.currentUserId()
    const bearer = bearerOf(request)
    if (userId === null && !PUBLIC_OPS.has(op) && !(op === 'getIceServers' && bearer)) {
      throw httpError('unauthorized')
    }

    const text = await request.text()
    let body: unknown = undefined
    if (text !== '') {
      try {
        body = JSON.parse(text)
      } catch {
        throw httpError('bad_request')
      }
    }

    const req = {
      path: parsePath(route, match),
      query: parseQuery(url.searchParams),
      body,
      userId,
      bearer,
    }
    // Обработчик выбран по op, его типы — из контракта; здесь вход разобран из строк.
    const handler = handlers[op] as unknown as (req: MockRequest<Op>) => {
      status: number
      body?: unknown
    }
    const result = handler(req as MockRequest<Op>)
    const response =
      result.status === 204 || !('body' in result)
        ? new Response(null, { status: result.status })
        : json(result.status, result.body)
    return { response, op }
  } catch (e) {
    if (e instanceof MockHttpError) return { response: errorResponse(e), op }
    console.error(`[mock] ${op} handler failed`, e)
    return { response: errorResponse(httpError('internal')), op }
  }
}

function abortError(): DOMException {
  return new DOMException('The operation was aborted.', 'AbortError')
}

function sleep(ms: number, signal: AbortSignal | null | undefined): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(abortError())
      return
    }
    const onAbort = () => {
      clearTimeout(timer)
      reject(abortError())
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}

function log(method: string, path: string, outcome: string, started: number): void {
  console.info(
    `[mock] ${method} ${path} → ${outcome} (${Math.round(performance.now() - started)} ms)`,
  )
}

/** Подставной fetch: уважает `signal` (отмена во время задержки — AbortError, как у fetch). */
export async function mockFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
  const request = new Request(input, init)
  const url = new URL(request.url, location.href)
  const path = url.pathname
  const isApi = path === '/api' || path.startsWith('/api/')
  if (url.origin !== location.origin || (!isApi && path !== '/ready' && path !== '/healthz')) {
    return fetch(input, init)
  }

  const signal = init?.signal ?? (input instanceof Request ? input.signal : undefined)
  const started = performance.now()
  try {
    await sleep(nextDelay(), signal)
  } catch (e) {
    log(request.method, path, 'aborted', started)
    throw e
  }
  if (isOffline()) {
    log(request.method, path, 'network error (offline)', started)
    throw new TypeError('Failed to fetch')
  }

  const { response } = await handle(request, url)
  if (signal?.aborted) {
    log(request.method, path, 'aborted', started)
    throw abortError()
  }
  log(request.method, path, String(response.status), started)
  return response
}
