import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, call, DEFAULT_TIMEOUT_MS, setTransport } from './http'
import { withRetry } from './idempotency'

/** Транспорт без сети: ответ не приходит, пока запрос не оборван его сигналом. */
function hangingTransport(): typeof fetch {
  return (_input, init) =>
    new Promise<Response>((_resolve, reject) => {
      const signal = init?.signal
      // Как настоящий fetch: уже отменённый сигнал — отказ сразу.
      if (signal?.aborted) {
        reject(new DOMException('aborted', 'AbortError'))
        return
      }
      signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')), {
        once: true,
      })
    })
}

async function errorOf(p: Promise<unknown>): Promise<ApiError> {
  try {
    await p
  } catch (e) {
    if (e instanceof ApiError) return e
    throw e
  }
  throw new Error('запрос завершился без ошибки')
}

describe('call: таймаут и отмена', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    setTransport(hangingTransport())
  })
  afterEach(() => {
    setTransport(null)
    vi.useRealTimers()
  })

  it('по истечении таймаута по умолчанию — ApiError timeout', async () => {
    const result = errorOf(call('getMe', {}))
    await vi.advanceTimersByTimeAsync(DEFAULT_TIMEOUT_MS - 1)
    let settled = false
    void result.then(() => (settled = true))
    await Promise.resolve()
    expect(settled).toBe(false)
    await vi.advanceTimersByTimeAsync(1)
    const err = await result
    expect(err.code).toBe('timeout')
    expect(err.status).toBe(0)
  })

  it('таймаут переопределяется на запрос', async () => {
    const result = errorOf(call('getMe', {}, { timeoutMs: 100 }))
    await vi.advanceTimersByTimeAsync(100)
    expect((await result).code).toBe('timeout')
  })

  it('отмена вызывающим — aborted, а не timeout', async () => {
    const controller = new AbortController()
    const result = errorOf(call('getMe', {}, { signal: controller.signal }))
    await vi.advanceTimersByTimeAsync(10)
    controller.abort()
    expect((await result).code).toBe('aborted')
  })

  it('уже отменённый сигнал — aborted', async () => {
    const controller = new AbortController()
    controller.abort()
    expect((await errorOf(call('getMe', {}, { signal: controller.signal }))).code).toBe('aborted')
  })

  it('успешный ответ снимает таймер', async () => {
    setTransport(() => Promise.resolve(new Response('{"id":1}', { status: 200 })))
    await expect(call('getMe', {})).resolves.toEqual({ id: 1 })
    expect(vi.getTimerCount()).toBe(0)
  })

  it('withRetry повторяет запрос после таймаута', async () => {
    let attempts = 0
    setTransport((input, init) => {
      attempts++
      if (attempts === 1) return hangingTransport()(input, init)
      return Promise.resolve(new Response('{"id":1}', { status: 200 }))
    })
    const result = withRetry(() => call('getMe', {}, { timeoutMs: 100 }), { baseDelayMs: 10 })
    await vi.advanceTimersByTimeAsync(100)
    await vi.advanceTimersByTimeAsync(20)
    await expect(result).resolves.toEqual({ id: 1 })
    expect(attempts).toBe(2)
  })
})
