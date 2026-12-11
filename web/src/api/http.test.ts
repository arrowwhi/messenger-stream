import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from './errors'
import { call, DEFAULT_TIMEOUT_MS, setTransport } from './http'
import { withRetry } from './idempotency'

/** Транспорт, который не отвечает, пока запрос не отменят (как fetch к зависшему серверу). */
function hangingTransport(seen: AbortSignal[] = []): typeof fetch {
  return (_input, init) =>
    new Promise<Response>((_resolve, reject) => {
      const signal = init?.signal
      if (!signal) return
      seen.push(signal)
      const fail = () => reject(new DOMException('The operation was aborted.', 'AbortError'))
      if (signal.aborted) fail()
      else signal.addEventListener('abort', fail, { once: true })
    })
}

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

async function caught(p: Promise<unknown>): Promise<ApiError> {
  try {
    await p
  } catch (e) {
    expect(e).toBeInstanceOf(ApiError)
    return e as ApiError
  }
  throw new Error('запрос не упал')
}

describe('call: таймаут', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    setTransport(null)
    vi.useRealTimers()
  })

  it('по умолчанию через DEFAULT_TIMEOUT_MS превращает зависший запрос в network', async () => {
    setTransport(hangingTransport())
    const result = caught(call('getMe', {}))

    await vi.advanceTimersByTimeAsync(DEFAULT_TIMEOUT_MS - 1)
    let settled = false
    void result.then(() => (settled = true))
    await Promise.resolve()
    expect(settled).toBe(false)

    await vi.advanceTimersByTimeAsync(1)
    const err = await result
    expect(err.code).toBe('network')
    expect(err.status).toBe(0)
  })

  it('timeoutMs задаёт свой срок', async () => {
    setTransport(hangingTransport())
    const result = caught(call('getMe', {}, { timeoutMs: 1000 }))
    await vi.advanceTimersByTimeAsync(1000)
    expect((await result).code).toBe('network')
  })

  it('timeoutMs: 0 отключает таймаут', async () => {
    const seen: AbortSignal[] = []
    setTransport(hangingTransport(seen))
    const controller = new AbortController()
    const result = caught(call('getMe', {}, { timeoutMs: 0, signal: controller.signal }))
    await vi.advanceTimersByTimeAsync(DEFAULT_TIMEOUT_MS * 10)
    expect(seen[0]?.aborted).toBe(false)
    controller.abort()
    expect((await result).code).toBe('aborted')
  })

  it('отмена снаружи до таймаута — aborted, а не network', async () => {
    setTransport(hangingTransport())
    const controller = new AbortController()
    const result = caught(call('getMe', {}, { signal: controller.signal }))
    await vi.advanceTimersByTimeAsync(1000)
    controller.abort()
    expect((await result).code).toBe('aborted')
  })

  it('уже отменённый сигнал — aborted сразу', async () => {
    setTransport(hangingTransport())
    const controller = new AbortController()
    controller.abort()
    expect((await caught(call('getMe', {}, { signal: controller.signal }))).code).toBe('aborted')
  })

  it('таймер снимается после ответа и не трогает следующий запрос', async () => {
    const seen: AbortSignal[] = []
    setTransport((_input, init) => {
      if (init?.signal) seen.push(init.signal)
      return Promise.resolve(json(200, { id: 1 }))
    })
    await expect(call('getMe', {})).resolves.toEqual({ id: 1 })
    expect(vi.getTimerCount()).toBe(0)
    await vi.advanceTimersByTimeAsync(DEFAULT_TIMEOUT_MS * 2)
    expect(seen[0]?.aborted).toBe(false)
  })

  it('таймаут покрывает и чтение тела ответа', async () => {
    setTransport((_input, init) => {
      const signal = init?.signal
      const body = new ReadableStream<Uint8Array>({
        start(controller) {
          signal?.addEventListener('abort', () => controller.error(signal.reason), {
            once: true,
          })
        },
      })
      return Promise.resolve(new Response(body, { status: 200 }))
    })
    const result = caught(call('getMe', {}, { timeoutMs: 500 }))
    await vi.advanceTimersByTimeAsync(500)
    expect((await result).code).toBe('network')
  })

  it('withRetry повторяет после таймаута и получает ответ', async () => {
    let calls = 0
    setTransport((input, init) => {
      calls++
      if (calls === 1) return hangingTransport()(input, init)
      return Promise.resolve(json(201, { id: 7 }))
    })
    const result = withRetry(() => call('getMe', {}, { timeoutMs: 1000 }), { baseDelayMs: 10 })
    await vi.advanceTimersByTimeAsync(1000)
    await vi.advanceTimersByTimeAsync(20)
    await expect(result).resolves.toEqual({ id: 7 })
    expect(calls).toBe(2)
  })
})
