// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  fakeAudioContextClass,
  type FakeAudioOptions,
} from '@/features/notification-sound/testing/fakeAudioContext'

async function setup(options: FakeAudioOptions) {
  const fake = fakeAudioContextClass(options)
  vi.stubGlobal('AudioContext', fake.FakeAudioContext)
  const ringtone = await import('./ringtone')
  return { ...fake, ringtone }
}

describe('синтез рингтона', () => {
  beforeEach(() => {
    vi.resetModules()
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('играет рисунок из двух тонов по кругу и останавливается', async () => {
    const { ringtone, instances } = await setup({ state: 'running' })
    const stop = ringtone.startRingtone()
    await vi.advanceTimersByTimeAsync(0)
    const ctx = instances[0]!
    expect(ctx.oscillators).toHaveLength(2)
    await vi.advanceTimersByTimeAsync(ringtone.RING_PERIOD_MS)
    expect(ctx.oscillators).toHaveLength(4)
    stop()
    expect(ctx.oscillators[2]!.stop).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(ringtone.RING_PERIOD_MS * 3)
    expect(ctx.oscillators).toHaveLength(4)
  })

  it('остановка до запуска контекста — ничего не играет', async () => {
    const { ringtone, instances } = await setup({ state: 'suspended', resume: 'ok' })
    const stop = ringtone.startRingtone()
    stop()
    await vi.advanceTimersByTimeAsync(ringtone.RING_PERIOD_MS)
    expect(instances[0]!.oscillators).toHaveLength(0)
  })

  it('suspended без успешного resume — молчит без исключения', async () => {
    const { ringtone, instances } = await setup({ state: 'suspended', resume: 'reject' })
    const stop = ringtone.startRingtone()
    await vi.advanceTimersByTimeAsync(ringtone.RING_PERIOD_MS)
    expect(instances[0]!.oscillators).toHaveLength(0)
    expect(() => stop()).not.toThrow()
  })
})
