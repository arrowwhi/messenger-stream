// Обёртка над fetch для API сервиса. Адреса относительные: в проде фронтенд
// отдаёт сам Go-сервис, в разработке запросы проксирует Vite.

/** Ошибка API в формате сервиса: {"error": {"code", "message"}}. */
export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

interface ErrorBody {
  error?: { code?: string; message?: string }
}

export async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  headers.set('Accept', 'application/json')
  if (init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  // Cookie сессии (этап 1) уходит автоматически: тот же origin.
  const response = await fetch(path, { ...init, headers, credentials: 'same-origin' })

  const body: unknown = await response.json().catch(() => null)

  if (!response.ok) {
    const error = (body as ErrorBody | null)?.error
    throw new ApiError(
      response.status,
      error?.code ?? 'http_error',
      error?.message ?? `Сервер ответил ${response.status}`,
    )
  }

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
