// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fakeAudioContextClass, type FakeAudioOptions } from '../testing/fakeAudioContext'

/** Свежие модули (контекст вкладки — синглтон модуля) с подставным AudioContext. */
async function setup(options: FakeAudioOptions) {
  const fake = fakeAudioContextClass(options)
  vi.stubGlobal('AudioContext', fake.FakeAudioContext)
  const audio = await import('./audioContext')
  const tone = await import('./tone')
  return { ...fake, audio, tone }
}

describe('сигнал сообщения', () => {
  beforeEach(() => {
    vi.resetModules()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('контекст в running — создаются два генератора с огибающей', async () => {
    const { tone, instances } = await setup({ state: 'running' })
    await expect(tone.playMessageSound()).resolves.toBe(true)
    const ctx = instances[0]!
    expect(ctx.oscillators).toHaveLength(2)
    expect(ctx.oscillators.map((o) => o.frequency.setValueAtTime.mock.calls[0]?.[0])).toEqual([
      880, 1320,
    ])
    for (const osc of ctx.oscillators) {
      expect(osc.start).toHaveBeenCalledTimes(1)
      expect(osc.stop).toHaveBeenCalledTimes(1)
    }
    const end = ctx.oscillators[1]!.stop.mock.calls[0]![0] as number
    expect(end).toBeCloseTo(0.15)
  })

  it('suspended и resume удался — звук играет', async () => {
    const { tone, instances } = await setup({ state: 'suspended', resume: 'ok' })
    await expect(tone.playMessageSound()).resolves.toBe(true)
    expect(instances[0]!.resume).toHaveBeenCalledTimes(1)
    expect(instances[0]!.oscillators).toHaveLength(2)
  })

  it('suspended и resume не перевёл в running — звук пропущен без исключения', async () => {
    const { tone, instances } = await setup({ state: 'suspended', resume: 'ignored' })
    await expect(tone.playMessageSound()).resolves.toBe(false)
    expect(instances[0]!.oscillators).toHaveLength(0)
  })

  it('suspended и resume отклонён — звук пропущен без исключения', async () => {
    const { tone, instances } = await setup({ state: 'suspended', resume: 'reject' })
    await expect(tone.playMessageSound()).resolves.toBe(false)
    expect(instances[0]!.oscillators).toHaveLength(0)
  })

  it('без Web Audio — тишина без исключения', async () => {
    vi.stubGlobal('AudioContext', undefined)
    const tone = await import('./tone')
    await expect(tone.playMessageSound()).resolves.toBe(false)
  })

  it('контекст создаётся лениво и один на вкладку', async () => {
    const { audio, tone, instances } = await setup({ state: 'running' })
    expect(instances).toHaveLength(0)
    await tone.playMessageSound()
    await tone.playMessageSound()
    expect(instances).toHaveLength(1)
    expect(audio.getAudioContext()).toBe(instances[0])
  })

  it('первый жест пользователя возобновляет контекст, разблокировка однократная', async () => {
    const { audio, instances } = await setup({ state: 'suspended', resume: 'ok' })
    const detach = audio.installAudioUnlock()
    expect(instances).toHaveLength(0)
    window.dispatchEvent(new Event('pointerdown'))
    expect(instances).toHaveLength(1)
    expect(instances[0]!.resume).toHaveBeenCalledTimes(1)
    window.dispatchEvent(new Event('keydown'))
    expect(instances[0]!.resume).toHaveBeenCalledTimes(1)
    detach()
  })
})
