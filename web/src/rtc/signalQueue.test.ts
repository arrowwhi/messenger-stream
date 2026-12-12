import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { type QueuedSignal, SignalQueue, type SignalQueueDeps } from './signalQueue'
import { SignalingError } from './signaling'

interface Sent {
  signal: QueuedSignal
  resolve(): void
  reject(e: unknown): void
}

function setup(over: Partial<SignalQueueDeps> = {}) {
  const sent: Sent[] = []
  const dropped: [QueuedSignal, string | null][] = []
  const gaveUp: string[] = []
  const retries: number[] = []
  const queue = new SignalQueue({
    send: (signal) =>
      new Promise<void>((resolve, reject) => {
        sent.push({ signal, resolve: () => resolve(), reject })
      }),
    retryDelaysMs: [100, 200, 400],
    onDropped: (s, code) => dropped.push([s, code]),
    onGiveUp: (to) => gaveUp.push(to),
    onRetry: (_, attempt) => retries.push(attempt),
    ...over,
  })
  return { queue, sent, dropped, gaveUp, retries }
}

const sig = (to: string, n: number): QueuedSignal => ({
  callId: 'c1',
  to,
  kind: 'candidate',
  data: { candidate: `cand-${n}` },
})

const label = (s: Sent) => `${s.signal.to}:${String(s.signal.data?.candidate)}`
const rateLimited = () => new SignalingError('rate_limited')
/** Дать отработать then/catch промисов. */
const flush = () => vi.advanceTimersByTimeAsync(0)

beforeEach(() => {
  vi.useFakeTimers()
})
afterEach(() => {
  vi.useRealTimers()
})

describe('SignalQueue: порядок', () => {
  it('к одному адресату в полёте один сигнал; следующий — только после ack', async () => {
    const { queue, sent } = setup()
    queue.enqueue(sig('a', 1))
    queue.enqueue(sig('a', 2))
    queue.enqueue(sig('a', 3))
    expect(sent.map(label)).toEqual(['a:cand-1'])
    expect(queue.pending('a')).toBe(3)

    sent[0]!.resolve()
    await flush()
    expect(sent.map(label)).toEqual(['a:cand-1', 'a:cand-2'])
    sent[1]!.resolve()
    await flush()
    sent[2]!.resolve()
    await flush()
    expect(sent.map(label)).toEqual(['a:cand-1', 'a:cand-2', 'a:cand-3'])
    expect(queue.pending('a')).toBe(0)
  })

  it('разные адресаты друг друга не ждут', () => {
    const { queue, sent } = setup()
    queue.enqueue(sig('a', 1))
    queue.enqueue(sig('b', 1))
    queue.enqueue(sig('a', 2))
    expect(sent.map(label)).toEqual(['a:cand-1', 'b:cand-1'])
  })
})

describe('SignalQueue: повтор после rate_limited', () => {
  it('повторяет тот же сигнал с паузой, следующий его не обгоняет', async () => {
    const { queue, sent, retries } = setup()
    const first = sig('a', 1)
    queue.enqueue(first)
    queue.enqueue(sig('a', 2))

    sent[0]!.reject(rateLimited())
    await flush()
    expect(sent).toHaveLength(1) // пауза, второй сигнал ждёт
    await vi.advanceTimersByTimeAsync(99)
    expect(sent).toHaveLength(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(sent).toHaveLength(2)
    expect(sent[1]!.signal).toBe(first) // тот же kind и data
    expect(retries).toEqual([1])

    // Второй отказ — пауза растёт.
    sent[1]!.reject(rateLimited())
    await vi.advanceTimersByTimeAsync(199)
    expect(sent).toHaveLength(2)
    await vi.advanceTimersByTimeAsync(1)
    expect(sent[2]!.signal).toBe(first)

    sent[2]!.resolve()
    await flush()
    expect(sent.map(label)).toEqual(['a:cand-1', 'a:cand-1', 'a:cand-1', 'a:cand-2'])
  })

  it('после успеха счётчик попыток обнуляется', async () => {
    const { queue, sent } = setup()
    queue.enqueue(sig('a', 1))
    queue.enqueue(sig('a', 2))
    sent[0]!.reject(rateLimited())
    await vi.advanceTimersByTimeAsync(100)
    sent[1]!.resolve()
    await flush()
    sent[2]!.reject(rateLimited())
    await vi.advanceTimersByTimeAsync(100) // снова первая пауза, а не вторая
    expect(sent.map(label)).toEqual(['a:cand-1', 'a:cand-1', 'a:cand-2', 'a:cand-2'])
  })

  it('исчерпал повторы — очередь адресата сброшена, onGiveUp', async () => {
    const { queue, sent, gaveUp } = setup()
    queue.enqueue(sig('a', 1))
    queue.enqueue(sig('a', 2))
    queue.enqueue(sig('b', 1))
    for (const delay of [100, 200, 400]) {
      sent
        .filter((s) => s.signal.to === 'a')
        .at(-1)!
        .reject(rateLimited())
      await vi.advanceTimersByTimeAsync(delay)
    }
    sent
      .filter((s) => s.signal.to === 'a')
      .at(-1)!
      .reject(rateLimited())
    await flush()
    expect(gaveUp).toEqual(['a'])
    expect(queue.pending('a')).toBe(0)
    expect(sent.filter((s) => s.signal.to === 'a')).toHaveLength(4) // 1 + 3 повтора
    expect(queue.pending('b')).toBe(1) // другой адресат не тронут

    // Новый сигнал тому же адресату идёт заново.
    queue.enqueue(sig('a', 3))
    expect(label(sent.at(-1)!)).toBe('a:cand-3')
  })

  it('другая ошибка или обрыв — сигнал пропущен, очередь идёт дальше', async () => {
    const { queue, sent, dropped } = setup()
    queue.enqueue(sig('a', 1))
    queue.enqueue(sig('a', 2))
    queue.enqueue(sig('a', 3))
    sent[0]!.reject(new SignalingError('not_in_call'))
    await flush()
    sent[1]!.reject(new Error('нет соединения'))
    await flush()
    expect(dropped.map(([s, code]) => [s.data?.candidate, code])).toEqual([
      ['cand-1', 'not_in_call'],
      ['cand-2', null],
    ])
    expect(sent.map(label)).toEqual(['a:cand-1', 'a:cand-2', 'a:cand-3'])
  })
})

describe('SignalQueue: сброс', () => {
  it('drop: ожидающий повтор отменён, запоздалый ответ игнорируется', async () => {
    const { queue, sent, dropped } = setup()
    queue.enqueue(sig('a', 1))
    queue.enqueue(sig('a', 2))
    sent[0]!.reject(rateLimited())
    await flush()
    queue.drop('a')
    await vi.advanceTimersByTimeAsync(1000)
    expect(sent).toHaveLength(1)
    expect(queue.pending('a')).toBe(0)

    // Сигнал в полёте при сбросе: его ack/error не трогает новую очередь.
    queue.enqueue(sig('a', 3))
    queue.enqueue(sig('a', 4))
    const inFlight = sent.at(-1)!
    queue.drop('a')
    queue.enqueue(sig('a', 5))
    inFlight.resolve()
    await flush()
    expect(sent.map(label)).toEqual(['a:cand-1', 'a:cand-3', 'a:cand-5'])
    expect(queue.pending('a')).toBe(1)
    expect(dropped).toEqual([])
  })

  it('reset сбрасывает все очереди', async () => {
    const { queue, sent } = setup()
    queue.enqueue(sig('a', 1))
    queue.enqueue(sig('a', 2))
    queue.enqueue(sig('b', 1))
    queue.enqueue(sig('b', 2))
    sent[1]!.reject(rateLimited())
    queue.reset()
    sent[0]!.resolve()
    await vi.advanceTimersByTimeAsync(1000)
    expect(sent).toHaveLength(2)
    expect(queue.pending('a')).toBe(0)
    expect(queue.pending('b')).toBe(0)
  })
})
