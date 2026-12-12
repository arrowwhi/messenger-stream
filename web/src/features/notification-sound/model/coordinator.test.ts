import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  HANDLED_WAIT_MS,
  createSoundCoordinator,
  type ChannelLike,
  type LocksLike,
  type SoundCoordinator,
} from './coordinator'

/** Web Locks на несколько «вкладок»: замок у первой, остальные ждут в очереди. */
function fakeLocks(): LocksLike {
  let held = false
  const queue: Array<() => void> = []
  const grantNext = () => {
    const next = queue.shift()
    if (next) next()
    else held = false
  }
  return {
    request(_name, options, callback) {
      return new Promise((resolve, reject) => {
        const grant = () => {
          held = true
          void callback().then(() => {
            grantNext()
            resolve(undefined)
          })
        }
        options.signal?.addEventListener('abort', () => {
          const i = queue.indexOf(grant)
          if (i >= 0) {
            queue.splice(i, 1)
            reject(new Error('aborted'))
          }
        })
        if (held) queue.push(grant)
        else grant()
      })
    },
  }
}

/** BroadcastChannel на несколько «вкладок»: кадр уходит всем, кроме отправителя. */
function fakeBus() {
  const channels = new Set<FakeChannel>()
  class FakeChannel implements ChannelLike {
    private listeners = new Set<(event: MessageEvent) => void>()
    constructor() {
      channels.add(this)
    }
    postMessage(data: unknown) {
      for (const ch of channels) {
        if (ch !== this) ch.listeners.forEach((l) => l({ data } as MessageEvent))
      }
    }
    addEventListener(_type: 'message', listener: (event: MessageEvent) => void) {
      this.listeners.add(listener)
    }
    removeEventListener(_type: 'message', listener: (event: MessageEvent) => void) {
      this.listeners.delete(listener)
    }
    close() {
      channels.delete(this)
    }
  }
  return { createChannel: () => new FakeChannel() }
}

interface Tab {
  coordinator: SoundCoordinator
  focused: boolean
  /** AudioContext вкладки в `running`. */
  audio: boolean
  /** Контекст вкладки разблокирован жестом. */
  unlock(): void
  play: ReturnType<typeof vi.fn<() => void>>
  /** Сообщение пришло в вкладку; правило по умолчанию разрешает звук. */
  receive(messageId: number, allowed?: boolean): void
}

/** Вкладка; по умолчанию её контекст уже разблокирован (`audio: false` — жеста не было). */
function openTab(
  locks: LocksLike | null,
  createChannel: (() => ChannelLike) | null,
  focused = false,
  audio = true,
): Tab {
  const waiting = new Set<() => void>()
  const tab = { focused, audio, play: vi.fn() } as unknown as Tab
  tab.unlock = () => {
    tab.audio = true
    for (const listener of [...waiting]) listener()
    waiting.clear()
  }
  tab.coordinator = createSoundCoordinator({
    locks,
    createChannel,
    isFocused: () => tab.focused,
    audioRunning: () => tab.audio,
    onAudioRunning: (listener) => {
      if (tab.audio) {
        listener()
        return () => {}
      }
      waiting.add(listener)
      return () => waiting.delete(listener)
    },
  })
  tab.receive = (messageId, allowed = true) =>
    tab.coordinator.handleMessage({ messageId, decide: () => allowed, play: tab.play })
  return tab
}

describe('координатор звука вкладок', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('ведущая — та, что первой взяла замок; после закрытия замок переходит', async () => {
    const locks = fakeLocks()
    const bus = fakeBus()
    const a = openTab(locks, bus.createChannel)
    const b = openTab(locks, bus.createChannel)
    await vi.advanceTimersByTimeAsync(0)
    expect(a.coordinator.isLeader()).toBe(true)
    expect(b.coordinator.isLeader()).toBe(false)
    a.coordinator.dispose()
    await vi.advanceTimersByTimeAsync(0)
    expect(b.coordinator.isLeader()).toBe(true)
  })

  it('вкладка в фокусе играет сама и шлёт отметку; ведущая при отметке молчит', async () => {
    const locks = fakeLocks()
    const bus = fakeBus()
    const leader = openTab(locks, bus.createChannel)
    const focused = openTab(locks, bus.createChannel, true)
    await vi.advanceTimersByTimeAsync(0)
    expect(leader.coordinator.isLeader()).toBe(true)

    leader.receive(10)
    focused.receive(10)
    expect(focused.play).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(HANDLED_WAIT_MS)
    expect(leader.play).not.toHaveBeenCalled()
  })

  it('отметка уходит, даже если вкладка в фокусе решила молчать', async () => {
    const locks = fakeLocks()
    const bus = fakeBus()
    const leader = openTab(locks, bus.createChannel)
    const focused = openTab(locks, bus.createChannel, true)
    await vi.advanceTimersByTimeAsync(0)

    // Отметка раньше, чем сообщение пришло в ведущую.
    focused.receive(11, false)
    leader.receive(11)
    await vi.advanceTimersByTimeAsync(HANDLED_WAIT_MS)
    expect(focused.play).not.toHaveBeenCalled()
    expect(leader.play).not.toHaveBeenCalled()
  })

  it('без отметки ведущая играет через ~200 мс, если правило разрешает', async () => {
    const locks = fakeLocks()
    const bus = fakeBus()
    const leader = openTab(locks, bus.createChannel)
    const other = openTab(locks, bus.createChannel)
    await vi.advanceTimersByTimeAsync(0)

    leader.receive(12)
    other.receive(12)
    await vi.advanceTimersByTimeAsync(HANDLED_WAIT_MS - 1)
    expect(leader.play).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(leader.play).toHaveBeenCalledTimes(1)
    expect(other.play).not.toHaveBeenCalled()

    leader.receive(13, false)
    await vi.advanceTimersByTimeAsync(HANDLED_WAIT_MS)
    expect(leader.play).toHaveBeenCalledTimes(1)
  })

  it('не ведущая и не в фокусе вкладка молчит', async () => {
    const locks = fakeLocks()
    const bus = fakeBus()
    openTab(locks, bus.createChannel)
    const other = openTab(locks, bus.createChannel)
    await vi.advanceTimersByTimeAsync(0)
    other.receive(14)
    await vi.advanceTimersByTimeAsync(HANDLED_WAIT_MS * 2)
    expect(other.play).not.toHaveBeenCalled()
  })

  it('без Web Locks каждая вкладка играет сама по правилу и считается ведущей', () => {
    const bus = fakeBus()
    const a = openTab(null, bus.createChannel)
    const b = openTab(null, bus.createChannel)
    a.receive(15)
    b.receive(15)
    b.receive(16, false)
    expect(a.coordinator.isLeader()).toBe(true)
    expect(a.play).toHaveBeenCalledTimes(1)
    expect(b.play).toHaveBeenCalledTimes(1)
  })

  it('без BroadcastChannel каждая вкладка играет сама по правилу', async () => {
    const locks = fakeLocks()
    const a = openTab(locks, null)
    const b = openTab(locks, null)
    await vi.advanceTimersByTimeAsync(0)
    a.receive(17)
    b.receive(17)
    expect(a.play).toHaveBeenCalledTimes(1)
    expect(b.play).toHaveBeenCalledTimes(1)
  })

  it('вкладка без разблокированного контекста не претендует на роль ведущей', async () => {
    const locks = fakeLocks()
    const bus = fakeBus()
    const silent = openTab(locks, bus.createChannel, false, false)
    const unlocked = openTab(locks, bus.createChannel)
    await vi.advanceTimersByTimeAsync(0)
    expect(silent.coordinator.isLeader()).toBe(false)
    expect(unlocked.coordinator.isLeader()).toBe(true)

    unlocked.receive(20)
    silent.receive(20)
    await vi.advanceTimersByTimeAsync(HANDLED_WAIT_MS)
    expect(unlocked.play).toHaveBeenCalledTimes(1)

    // Ведущая закрылась — замок переходит, только когда контекст разблокирован жестом.
    unlocked.coordinator.dispose()
    await vi.advanceTimersByTimeAsync(0)
    expect(silent.coordinator.isLeader()).toBe(false)
    silent.unlock()
    await vi.advanceTimersByTimeAsync(0)
    expect(silent.coordinator.isLeader()).toBe(true)
  })

  it('вкладка в фокусе без разблокированного контекста не шлёт отметку — играет ведущая', async () => {
    const locks = fakeLocks()
    const bus = fakeBus()
    const leader = openTab(locks, bus.createChannel)
    const focused = openTab(locks, bus.createChannel, true, false)
    await vi.advanceTimersByTimeAsync(0)
    expect(leader.coordinator.isLeader()).toBe(true)

    focused.receive(21)
    leader.receive(21)
    await vi.advanceTimersByTimeAsync(HANDLED_WAIT_MS)
    expect(focused.play).not.toHaveBeenCalled()
    expect(leader.play).toHaveBeenCalledTimes(1)
  })

  it('вкладка в фокусе без разблокированного контекста, но этот чат открыт — отметка, ведущая молчит', async () => {
    const locks = fakeLocks()
    const bus = fakeBus()
    const leader = openTab(locks, bus.createChannel)
    const focused = openTab(locks, bus.createChannel, true, false)
    await vi.advanceTimersByTimeAsync(0)

    focused.receive(22, false)
    leader.receive(22)
    await vi.advanceTimersByTimeAsync(HANDLED_WAIT_MS)
    expect(leader.play).not.toHaveBeenCalled()
  })

  it('после dispose ведущая не играет отложенный звук', async () => {
    const locks = fakeLocks()
    const bus = fakeBus()
    const leader = openTab(locks, bus.createChannel)
    await vi.advanceTimersByTimeAsync(0)
    leader.receive(18)
    leader.coordinator.dispose()
    await vi.advanceTimersByTimeAsync(HANDLED_WAIT_MS)
    expect(leader.play).not.toHaveBeenCalled()
    expect(leader.coordinator.isLeader()).toBe(false)
  })
})
