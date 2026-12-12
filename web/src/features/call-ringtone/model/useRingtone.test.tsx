// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useRingtone, type RingingCall } from './useRingtone'

const ring = vi.hoisted(() => ({ start: vi.fn(), stop: vi.fn(), signal: vi.fn(), leader: true }))

vi.mock('../lib/ringtone', () => ({
  startRingtone: () => {
    ring.start()
    return ring.stop
  },
  playCallWaitingSignal: () => {
    ring.signal()
    return Promise.resolve(true)
  },
}))

vi.mock('@/features/notification-sound', () => ({
  useIsSoundLeader: () => ring.leader,
}))

const SOUND_KEY = 'stream.notifications.sound'

/** localStorage в памяти: у Node свой глобальный localStorage, он перекрывает jsdom. */
function memoryStorage(): Storage {
  const data = new Map<string, string>()
  return {
    get length() {
      return data.size
    },
    clear: () => data.clear(),
    getItem: (key) => data.get(key) ?? null,
    key: (i) => [...data.keys()][i] ?? null,
    removeItem: (key) => void data.delete(key),
    setItem: (key, value) => void data.set(key, String(value)),
  }
}

function setSound(on: boolean) {
  localStorage.setItem(SOUND_KEY, on ? '1' : '0')
  window.dispatchEvent(new StorageEvent('storage', { key: SOUND_KEY }))
}

function call(id: string): RingingCall {
  return { callId: id }
}

interface Props {
  incoming: RingingCall | null
  inCall?: boolean
}

function mount(initial: RingingCall | null, inCall = false) {
  return renderHook(({ incoming, inCall }: Props) => useRingtone(incoming, { inCall }), {
    initialProps: { incoming: initial, inCall } as Props,
  })
}

describe('useRingtone', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    ring.start.mockClear()
    ring.stop.mockClear()
    ring.signal.mockClear()
    ring.leader = true
    vi.stubGlobal('localStorage', memoryStorage())
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('входящий вызов — рингтон стартует', () => {
    mount(call('a'))
    expect(ring.start).toHaveBeenCalledTimes(1)
    expect(ring.stop).not.toHaveBeenCalled()
  })

  it('без вызова — тишина', () => {
    mount(null)
    expect(ring.start).not.toHaveBeenCalled()
  })

  it.each(['принят', 'отклонён', 'истёк по таймауту контроллера', 'отвечен в другой вкладке'])(
    'вызов %s (incoming → null) — рингтон останавливается',
    () => {
      const view = mount(call('a'))
      view.rerender({ incoming: null })
      expect(ring.stop).toHaveBeenCalledTimes(1)
    },
  )

  it('рингтон без снятия вызова сам не останавливается (истечение — дело контроллера)', () => {
    mount(call('a'))
    vi.advanceTimersByTime(10 * 60_000)
    expect(ring.stop).not.toHaveBeenCalled()
  })

  it('уже в звонке — один короткий сигнал вместо цикла', () => {
    const view = mount(call('a'), true)
    expect(ring.signal).toHaveBeenCalledTimes(1)
    expect(ring.start).not.toHaveBeenCalled()
    view.rerender({ incoming: call('a'), inCall: true })
    expect(ring.signal).toHaveBeenCalledTimes(1)
    view.rerender({ incoming: null, inCall: true })
    expect(ring.start).not.toHaveBeenCalled()
  })

  it('уже в звонке, но «Звук» выключен — без сигнала', () => {
    localStorage.setItem(SOUND_KEY, '0')
    mount(call('a'), true)
    expect(ring.signal).not.toHaveBeenCalled()
  })

  it('размонтирование — рингтон останавливается', () => {
    const view = mount(call('a'))
    view.unmount()
    expect(ring.stop).toHaveBeenCalledTimes(1)
  })

  it('смена callId — прежний остановлен, новый запущен', () => {
    const view = mount(call('a'))
    view.rerender({ incoming: call('b') })
    expect(ring.stop).toHaveBeenCalledTimes(1)
    expect(ring.start).toHaveBeenCalledTimes(2)
  })

  it('тот же вызов новым объектом — рингтон не перезапускается', () => {
    const first = call('a')
    const view = mount(first)
    view.rerender({ incoming: { ...first } })
    expect(ring.start).toHaveBeenCalledTimes(1)
    expect(ring.stop).not.toHaveBeenCalled()
  })

  it('«Звук» выключен — не стартует', () => {
    localStorage.setItem(SOUND_KEY, '0')
    mount(call('a'))
    expect(ring.start).not.toHaveBeenCalled()
  })

  it('«Звук» выключили во время рингтона — останавливается', () => {
    mount(call('a'))
    act(() => setSound(false))
    expect(ring.stop).toHaveBeenCalledTimes(1)
  })

  it('не ведущая вкладка — не играет', () => {
    ring.leader = false
    mount(call('a'))
    expect(ring.start).not.toHaveBeenCalled()
  })
})
