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

  it('разблокировка: слушатели снимаются, только когда контекст перешёл в running', async () => {
    const { audio, instances } = await setup({ state: 'suspended', resume: 'second' })
    const ready = vi.fn()
    audio.onAudioRunning(ready)
    const detach = audio.installAudioUnlock()
    expect(instances).toHaveLength(0)

    // Первое событие браузер жестом не засчитал — контекст остался suspended.
    window.dispatchEvent(new Event('pointerdown'))
    await Promise.resolve()
    expect(instances).toHaveLength(1)
    expect(instances[0]!.state).toBe('suspended')
    expect(ready).not.toHaveBeenCalled()

    window.dispatchEvent(new Event('click'))
    await vi.waitFor(() => expect(instances[0]!.state).toBe('running'))
    expect(ready).toHaveBeenCalledTimes(1)
    expect(audio.isAudioRunning()).toBe(true)

    // Разблокирован — слушатели сняты, новых resume() нет.
    const calls = instances[0]!.resume.mock.calls.length
    window.dispatchEvent(new Event('keydown'))
    window.dispatchEvent(new Event('pointerup'))
    expect(instances[0]!.resume.mock.calls.length).toBe(calls)
    detach()
  })

  it('слушает pointerdown, pointerup, click и keydown', async () => {
    for (const type of ['pointerdown', 'pointerup', 'click', 'keydown']) {
      vi.resetModules()
      const { audio, instances } = await setup({ state: 'suspended', resume: 'ok' })
      const detach = audio.installAudioUnlock()
      window.dispatchEvent(new Event(type))
      await vi.waitFor(() => expect(instances[0]?.state).toBe('running'))
      detach()
    }
  })

  it('сигнал сообщения — не чаще раза в 1,5 с на вкладку', async () => {
    const { tone, instances } = await setup({ state: 'running' })
    let now = 10_000
    const clock = vi.spyOn(Date, 'now').mockImplementation(() => now)
    await expect(tone.playMessageSound()).resolves.toBe(true)
    now += tone.MESSAGE_SOUND_MIN_INTERVAL_MS - 1
    await expect(tone.playMessageSound()).resolves.toBe(false)
    expect(instances[0]!.oscillators).toHaveLength(2)
    now += 1
    await expect(tone.playMessageSound()).resolves.toBe(true)
    expect(instances[0]!.oscillators).toHaveLength(4)
    clock.mockRestore()
  })
})
