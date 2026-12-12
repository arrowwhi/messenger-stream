// Подставной AudioContext для тестов звука: записывает созданные генераторы, состояние
// `suspended` / `running` и вызовы resume(). Только для тестов — прод-код его не импортирует.

import { vi } from 'vitest'

function fakeParam() {
  return {
    value: 0,
    setValueAtTime: vi.fn(),
    linearRampToValueAtTime: vi.fn(),
    cancelScheduledValues: vi.fn(),
  }
}

export interface FakeGain {
  gain: ReturnType<typeof fakeParam>
  connect: ReturnType<typeof vi.fn>
  disconnect: ReturnType<typeof vi.fn>
}

export interface FakeOscillator {
  type: string
  frequency: ReturnType<typeof fakeParam>
  connect: ReturnType<typeof vi.fn>
  disconnect: ReturnType<typeof vi.fn>
  start: ReturnType<typeof vi.fn>
  stop: ReturnType<typeof vi.fn>
  onended: (() => void) | null
}

export interface FakeAudioOptions {
  /** Начальное состояние контекста. */
  state?: AudioContextState
  /**
   * Что делает resume(): переводит в running, оставляет как есть, бросает или переводит
   * в running только со второго вызова (первый жест браузер не засчитал).
   */
  resume?: 'ok' | 'ignored' | 'reject' | 'second'
}

/** Класс-подстановка для `window.AudioContext` и список созданных экземпляров. */
export function fakeAudioContextClass(options: FakeAudioOptions = {}) {
  const instances: FakeAudioContext[] = []

  class FakeAudioContext {
    state: AudioContextState = options.state ?? 'running'
    currentTime = 0
    destination = {}
    oscillators: FakeOscillator[] = []
    gains: FakeGain[] = []
    resume = vi.fn(async () => {
      if (options.resume === 'reject') throw new Error('not allowed')
      if (options.resume === 'ignored') return
      if (options.resume === 'second' && this.resume.mock.calls.length < 2) return
      this.state = 'running'
    })

    constructor() {
      instances.push(this)
    }

    createOscillator(): FakeOscillator {
      const osc: FakeOscillator = {
        type: '',
        frequency: fakeParam(),
        connect: vi.fn(),
        disconnect: vi.fn(),
        start: vi.fn(),
        stop: vi.fn(),
        onended: null,
      }
      this.oscillators.push(osc)
      return osc
    }

    createGain(): FakeGain {
      const gain: FakeGain = { gain: fakeParam(), connect: vi.fn(), disconnect: vi.fn() }
      this.gains.push(gain)
      return gain
    }
  }

  return { FakeAudioContext, instances }
}

export type FakeAudioContext = InstanceType<
  ReturnType<typeof fakeAudioContextClass>['FakeAudioContext']
>
