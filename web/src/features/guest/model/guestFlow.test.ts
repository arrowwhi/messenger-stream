import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/api'
import {
  CONNECT_TIMEOUT_MS,
  DEFAULT_RETRY_AFTER_S,
  GuestFlow,
  MIN_RETRY_AFTER_S,
} from './guestFlow'
import { PREVIEW, SESSION, fakeDeps, flush, type FakeDeps } from './testing'
import type { GuestFlowState } from './types'

const LINK = 'demo'
const KEY = `stream.guest.${LINK}`

let flow: GuestFlow | null = null

function setup(prepare?: (deps: FakeDeps) => void) {
  const deps = fakeDeps()
  prepare?.(deps)
  flow = new GuestFlow(LINK, deps)
  return { deps, flow }
}

function kind(f: GuestFlow): GuestFlowState['kind'] {
  return f.getState().kind
}

/** Проверка → форма → сессия → ready → звонок (фаза preparing у контроллера). */
async function enterCall(f: GuestFlow, deps: FakeDeps, name = 'Катя') {
  f.start()
  await flush()
  f.submit(name)
  await flush()
  deps.ws.setStatus({ kind: 'open' })
  await flush()
}

afterEach(() => {
  flow?.stop()
  flow = null
  vi.restoreAllMocks()
  vi.useRealTimers()
})

/** Проверка → форма → сессия: модель ждёт `ready` на `/ws/guest`. */
async function submitAndWait(f: GuestFlow, name = 'Катя') {
  f.start()
  await flush()
  f.submit(name)
  await flush()
}

describe('GuestFlow: проверка ссылки', () => {
  it('рабочая ссылка — форма входа с превью', async () => {
    const { deps, flow } = setup()
    flow.start()
    expect(kind(flow)).toBe('checking')
    await flush()
    const state = flow.getState()
    expect(state).toMatchObject({ kind: 'entry', preview: PREVIEW, name: '', submitting: false })
    expect(deps.preview).toHaveBeenCalledWith(LINK, expect.any(AbortSignal))
  })

  it('мест нет по превью — «комната заполнена»', async () => {
    const { flow } = setup((d) => d.preview.mockResolvedValue({ ...PREVIEW, count: 5 }))
    flow.start()
    await flush()
    expect(flow.getState()).toEqual({ kind: 'error', error: 'room_full', retryAt: null })
  })

  it.each([
    [new ApiError(404, 'guest_link_invalid', 'x'), 'invalid'],
    [new ApiError(0, 'network', 'x'), 'network'],
    [new ApiError(500, 'internal', 'x'), 'failed'],
  ] as const)('ошибка превью %#: %s', async (error, expected) => {
    const { flow } = setup((d) => d.preview.mockRejectedValue(error))
    flow.start()
    await flush()
    expect(flow.getState()).toEqual({ kind: 'error', error: expected, retryAt: null })
  })

  it('429 — пауза из retry_after, повтор раньше срока не уходит', async () => {
    const now = 1_000_000
    const { deps, flow } = setup((d) => {
      d.preview.mockRejectedValueOnce(new ApiError(429, 'rate_limited', 'x', { retryAfter: 30 }))
      d.now = () => now
    })
    flow.start()
    await flush()
    expect(flow.getState()).toEqual({ kind: 'error', error: 'rate_limited', retryAt: now + 30_000 })
    flow.retry()
    expect(deps.preview).toHaveBeenCalledTimes(1)
  })

  it('«Повторить» после сбоя проверяет ссылку заново', async () => {
    const { deps, flow } = setup((d) =>
      d.preview.mockRejectedValueOnce(new ApiError(0, 'network', 'x')),
    )
    flow.start()
    await flush()
    flow.retry()
    expect(kind(flow)).toBe('checking')
    await flush()
    expect(kind(flow)).toBe('entry')
    expect(deps.preview).toHaveBeenCalledTimes(2)
  })
})

describe('GuestFlow: вход', () => {
  it('имя обрезается; пустое и длиннее 32 символов не уходят на сервер', async () => {
    const { deps, flow } = setup()
    flow.start()
    await flush()
    flow.submit('   ')
    expect(flow.getState()).toMatchObject({ kind: 'entry', nameError: 'required' })
    flow.submit('я'.repeat(33))
    expect(flow.getState()).toMatchObject({ kind: 'entry', nameError: 'too_long' })
    // 32 эмодзи — 32 символа, хотя в UTF-16 их 64
    flow.submit('🙂'.repeat(32))
    expect(deps.createSession).toHaveBeenCalledWith(LINK, '🙂'.repeat(32), expect.any(AbortSignal))
  })

  it('удачный вход: токен во вкладке, /ws/guest, звонок и join({guest:true})', async () => {
    const { deps, flow } = setup()
    flow.start()
    await flush()
    flow.submit('  Катя  ')
    expect(flow.getState()).toMatchObject({ kind: 'entry', submitting: true, name: 'Катя' })
    await flush()
    expect(deps.createSession).toHaveBeenCalledWith(LINK, 'Катя', expect.any(AbortSignal))
    expect(kind(flow)).toBe('connecting')
    expect(deps.ws.connectGuest).toHaveBeenCalledWith(SESSION.guest_token)
    const stored = JSON.parse(deps.memory.get(KEY)!)
    expect(stored).toMatchObject({
      guestToken: SESSION.guest_token,
      callId: SESSION.call_id,
      chatTitle: PREVIEW.chat_title,
    })

    // Контроллер готов, ждём ready
    expect(kind(flow)).toBe('connecting')
    deps.ws.setStatus({ kind: 'open' })
    const state = flow.getState()
    expect(state.kind).toBe('call')
    const controller = deps.controllers[0]!
    expect(controller.join).toHaveBeenCalledWith({ guest: true })
    const snapshot = controller.getSnapshot()
    expect(snapshot.self).toEqual({ peerId: 'peer-katya', isGuest: true, canShareScreen: false })
    expect(snapshot.guestLink).toBeNull()
    expect(snapshot.participants.map((p) => p.name)).toEqual([
      'Анна Смирнова',
      'Олег Ким',
      'Маша Петрова',
      'Катя',
    ])
  })

  it('ready раньше контроллера — звонок, когда контроллер готов', async () => {
    let resolve!: () => void
    const { deps, flow } = setup((d) => {
      const create = d.createController
      d.createController = (input) =>
        new Promise((r) => {
          resolve = () => void create(input).then(r)
        })
    })
    flow.start()
    await flush()
    flow.submit('Катя')
    await flush()
    deps.ws.setStatus({ kind: 'open' })
    expect(kind(flow)).toBe('connecting')
    resolve()
    await flush()
    expect(kind(flow)).toBe('call')
  })

  it.each([
    [new ApiError(404, 'guest_link_invalid', 'x'), { kind: 'error', error: 'invalid' }],
    [new ApiError(409, 'room_full', 'x'), { kind: 'error', error: 'room_full' }],
    [
      new ApiError(422, 'validation_failed', 'x', { fields: { name: 'too_long' } }),
      { kind: 'entry', nameError: 'too_long', submitting: false },
    ],
    [new ApiError(0, 'network', 'x'), { kind: 'entry', alert: 'network', submitting: false }],
    [new ApiError(500, 'internal', 'x'), { kind: 'entry', alert: 'failed', submitting: false }],
  ] as const)('ошибка входа %#', async (error, expected) => {
    const { deps, flow } = setup((d) => d.createSession.mockRejectedValue(error))
    flow.start()
    await flush()
    flow.submit('Катя')
    await flush()
    expect(flow.getState()).toMatchObject(expected)
    expect(deps.memory.has(KEY)).toBe(false)
    expect(deps.ws.connectGuest).not.toHaveBeenCalled()
  })

  it('429 при входе: форма с паузой, без retry_after — минута', async () => {
    const now = 5_000
    const { deps, flow } = setup((d) => {
      d.createSession.mockRejectedValueOnce(new ApiError(429, 'rate_limited', 'x'))
      d.now = () => now
    })
    flow.start()
    await flush()
    flow.submit('Катя')
    await flush()
    expect(flow.getState()).toMatchObject({
      kind: 'entry',
      alert: 'rate_limited',
      retryAt: now + 60_000,
    })
    flow.submit('Катя')
    expect(deps.createSession).toHaveBeenCalledTimes(1)
  })
})

describe('GuestFlow: звонок и его конец', () => {
  it('«Выйти» — итог, токен удалён, соединение закрыто', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    const controller = deps.controllers[0]!
    controller.setPhase('active')
    controller.actions.leave()
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'left' })
    expect(deps.memory.has(KEY)).toBe(false)
    expect(deps.ws.disconnect).toHaveBeenCalled()
    expect(controller.dispose).toHaveBeenCalled()
  })

  it('call.ended своего звонка — итог «звонок завершён», токен удалён', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.ws.emitCallEnded('другой-звонок')
    expect(kind(flow)).toBe('call')
    deps.ws.emitCallEnded(SESSION.call_id)
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'ended' })
    expect(deps.memory.has(KEY)).toBe(false)
  })

  it('с итога — «Проверить ссылку ещё раз»: отозванная ссылка даёт ошибку', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.ws.emitCallEnded(SESSION.call_id)
    deps.preview.mockRejectedValue(new ApiError(404, 'guest_link_invalid', 'x'))
    flow.check()
    await flush()
    expect(flow.getState()).toMatchObject({ kind: 'error', error: 'invalid' })
  })

  it('call.join → room_full — «комната заполнена», токен удалён', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.controllers[0]!.setPhase('ended', 'room_full')
    expect(flow.getState()).toEqual({ kind: 'error', error: 'room_full', retryAt: null })
    expect(deps.memory.has(KEY)).toBe(false)
  })

  it('«Назад» на проверке микрофона — форма с тем же именем, сессия забыта', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps, 'Катя')
    deps.controllers[0]!.setPhase('idle')
    expect(deps.memory.has(KEY)).toBe(false)
    expect(deps.ws.disconnect).toHaveBeenCalled()
    await flush()
    expect(flow.getState()).toMatchObject({ kind: 'entry', name: 'Катя' })
  })

  it('4409 — «открыт в другой вкладке», токен остаётся; повтор возвращает звонок', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.ws.setStatus({ kind: 'closed', reason: 'replaced' })
    expect(flow.getState()).toEqual({ kind: 'error', error: 'replaced', retryAt: null })
    expect(deps.memory.has(KEY)).toBe(true)
    expect(deps.controllers[0]!.dispose).toHaveBeenCalled()

    flow.retry()
    expect(kind(flow)).toBe('connecting')
    expect(deps.ws.connectGuest).toHaveBeenCalledTimes(2)
    await flush()
    deps.ws.setStatus({ kind: 'open' })
    expect(kind(flow)).toBe('call')
    expect(deps.controllers).toHaveLength(2)
  })

  it('обрыв связи (reconnecting) не выводит из звонка — это дело контроллера', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.ws.setStatus({ kind: 'reconnecting', attempt: 1, nextAt: null })
    expect(kind(flow)).toBe('call')
  })
})

describe('GuestFlow: закрытие 4401', () => {
  /** Сессия во вкладке и новая модель, которая подключается с ней (перезагрузка вкладки). */
  async function reloadWithSession(deps: FakeDeps) {
    const first = new GuestFlow(LINK, deps)
    await enterCall(first, deps)
    first.stop()
    deps.preview.mockClear()
    const again = new GuestFlow(LINK, deps)
    flow = again
    again.start()
    expect(again.getState()).toEqual({ kind: 'connecting', lost: false })
    return again
  }

  it('после call.ended — «звонок завершён», ссылку не перепроверяем', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.preview.mockClear()
    deps.ws.emitCallEnded(SESSION.call_id)
    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    await flush()
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'ended' })
    expect(deps.preview).not.toHaveBeenCalled()
    expect(deps.memory.has(KEY)).toBe(false)
  })

  it('в звонке без call.ended (unauthorized/not_found на вход) — тоже конец звонка', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.preview.mockClear()
    // Ответ unauthorized на call.join движок показывает фазой failed, затем сервер шлёт 4401.
    deps.controllers[0]!.setPhase('failed')
    expect(kind(flow)).toBe('call')
    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    await flush()
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'ended' })
    expect(deps.preview).not.toHaveBeenCalled()
    expect(deps.memory.has(KEY)).toBe(false)
    expect(deps.controllers[0]!.dispose).toHaveBeenCalled()
  })

  it('на проверке микрофона (ещё не вошёл) — конец звонка, а не ошибка ссылки', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.preview.mockRejectedValue(new ApiError(404, 'guest_link_invalid', 'x'))
    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    await flush()
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'ended' })
    expect(deps.preview).toHaveBeenCalledTimes(1)
  })

  it('свой выход: 4401 раньше смены фазы контроллера — «вы вышли»', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    const controller = deps.controllers[0]!
    controller.setPhase('active')
    // Настоящий контроллер ждёт ack на call.leave и только потом сменит фазу.
    const leave = vi.fn()
    controller.actions.leave = leave
    deps.preview.mockClear()

    const state = flow.getState()
    if (state.kind !== 'call') throw new Error('ожидался звонок')
    state.controller.actions.leave()
    expect(leave).toHaveBeenCalledTimes(1)
    // Токен удалён сразу, не дожидаясь 4401.
    expect(deps.memory.has(KEY)).toBe(false)
    expect(kind(flow)).toBe('call')

    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    await flush()
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'left' })
    expect(deps.preview).not.toHaveBeenCalled()

    // Поздняя смена фазы контроллера итог не меняет.
    controller.setPhase('ended', 'ended')
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'left' })
  })

  it('свой выход: фаза сменилась раньше 4401 — «вы вышли», 4401 уже не слушаем', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.controllers[0]!.setPhase('active')
    deps.preview.mockClear()
    const state = flow.getState()
    if (state.kind !== 'call') throw new Error('ожидался звонок')
    state.controller.actions.leave()
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'left' })
    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    await flush()
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'left' })
    expect(deps.preview).not.toHaveBeenCalled()
    expect(deps.memory.has(KEY)).toBe(false)
  })

  it('«Выйти» из failed — тоже выход: токен удалён сразу, итог «вы вышли»', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    const controller = deps.controllers[0]!
    controller.setPhase('failed')
    const leave = vi.fn()
    controller.actions.leave = leave
    const state = flow.getState()
    if (state.kind !== 'call') throw new Error('ожидался звонок')
    state.controller.actions.leave()
    expect(leave).toHaveBeenCalledTimes(1)
    expect(deps.memory.has(KEY)).toBe(false)
    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'left' })
  })

  it('обрыв в звонке, затем 4401 на переподключении — звонок кончился без гостя', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.controllers[0]!.setPhase('active')
    deps.preview.mockClear()
    deps.ws.setStatus({ kind: 'reconnecting', attempt: 1, nextAt: null })
    expect(kind(flow)).toBe('call')
    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    await flush()
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'ended' })
    expect(deps.preview).not.toHaveBeenCalled()
    expect(deps.memory.has(KEY)).toBe(false)
  })

  it('свой выход, о котором сказал сервер (call.peer.left {left} о себе), — «вы вышли»', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    deps.controllers[0]!.setPhase('active')
    deps.ws.emitPeerLeft(SESSION.call_id, 'peer-anna')
    deps.ws.emitPeerLeft(SESSION.call_id, SESSION.peer.peer_id, 'lost')
    deps.ws.emitPeerLeft('другой-звонок', SESSION.peer.peer_id)
    expect(deps.memory.has(KEY)).toBe(true)
    deps.ws.emitPeerLeft(SESSION.call_id, SESSION.peer.peer_id)
    expect(deps.memory.has(KEY)).toBe(false)
    expect(kind(flow)).toBe('call')
    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    expect(flow.getState()).toEqual({ kind: 'ended', reason: 'left' })
  })

  it('«Отмена» на проверке микрофона — не выход: токен забыт через «Назад», форма', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps, 'Катя')
    const controller = deps.controllers[0]!
    controller.actions.leave = () => controller.setPhase('idle')
    const state = flow.getState()
    if (state.kind !== 'call') throw new Error('ожидался звонок')
    state.controller.actions.leave()
    await flush()
    expect(flow.getState()).toMatchObject({ kind: 'entry', name: 'Катя' })
  })

  it('до ready (перезагрузка с погасшим токеном), ссылка отозвана — «ссылка не работает»', async () => {
    const deps = fakeDeps()
    const again = await reloadWithSession(deps)
    deps.preview.mockRejectedValue(new ApiError(404, 'guest_link_invalid', 'x'))
    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    expect(deps.memory.has(KEY)).toBe(false)
    expect(kind(again)).toBe('checking')
    await flush()
    expect(again.getState()).toMatchObject({ kind: 'error', error: 'invalid' })
  })

  it('до ready, ссылка жива — форма входа', async () => {
    const deps = fakeDeps()
    const again = await reloadWithSession(deps)
    deps.ws.setStatus({ kind: 'closed', reason: 'auth' })
    await flush()
    expect(again.getState()).toMatchObject({ kind: 'entry', preview: PREVIEW })
    expect(deps.preview).toHaveBeenCalledTimes(1)
  })
})

describe('GuestFlow: пауза после 429', () => {
  it.each([
    ['retry_after: 0', 0, DEFAULT_RETRY_AFTER_S],
    ['без retry_after', undefined, DEFAULT_RETRY_AFTER_S],
    ['дробный retry_after', 0.2, MIN_RETRY_AFTER_S],
  ] as const)('ошибка превью, %s — «Повторить» ждёт паузу', async (_, retryAfter, pause) => {
    let now = 1_000_000
    const { deps, flow } = setup((d) => {
      d.preview.mockRejectedValueOnce(new ApiError(429, 'rate_limited', 'x', { retryAfter }))
      d.now = () => now
    })
    flow.start()
    await flush()
    expect(flow.getState()).toEqual({
      kind: 'error',
      error: 'rate_limited',
      retryAt: 1_000_000 + pause * 1000,
    })
    flow.retry()
    expect(deps.preview).toHaveBeenCalledTimes(1)
    now += pause * 1000 - 1
    flow.retry()
    expect(deps.preview).toHaveBeenCalledTimes(1)
    now += 1
    flow.retry()
    expect(deps.preview).toHaveBeenCalledTimes(2)
    await flush()
    expect(kind(flow)).toBe('entry')
  })

  it('429 с retry_after: 0 при входе — форма заблокирована на паузу', async () => {
    let now = 1_000_000
    const { deps, flow } = setup((d) => {
      d.createSession.mockRejectedValueOnce(
        new ApiError(429, 'rate_limited', 'x', { retryAfter: 0 }),
      )
      d.now = () => now
    })
    flow.start()
    await flush()
    flow.submit('Катя')
    await flush()
    expect(flow.getState()).toMatchObject({
      kind: 'entry',
      alert: 'rate_limited',
      retryAt: 1_000_000 + DEFAULT_RETRY_AFTER_S * 1000,
    })
    flow.submit('Катя')
    expect(deps.createSession).toHaveBeenCalledTimes(1)
    now += DEFAULT_RETRY_AFTER_S * 1000
    flow.submit('Катя')
    expect(deps.createSession).toHaveBeenCalledTimes(2)
  })
})

describe('GuestFlow: нет связи до ready', () => {
  it.each([
    ['reconnecting', { kind: 'reconnecting', attempt: 1, nextAt: null }],
    ['offline', { kind: 'offline' }],
  ] as const)(
    '%s — «нет связи», по таймауту ошибка, «Повторить» со старым токеном',
    async (_, lost) => {
      vi.useFakeTimers()
      const { deps, flow } = setup()
      await submitAndWait(flow)
      expect(flow.getState()).toEqual({ kind: 'connecting', lost: false })

      deps.ws.setStatus(lost)
      expect(flow.getState()).toEqual({ kind: 'connecting', lost: true })
      vi.advanceTimersByTime(CONNECT_TIMEOUT_MS - 1)
      expect(kind(flow)).toBe('connecting')
      vi.advanceTimersByTime(1)
      expect(flow.getState()).toEqual({ kind: 'error', error: 'network', retryAt: null })
      expect(deps.ws.disconnect).toHaveBeenCalled()
      expect(deps.controllers[0]!.dispose).toHaveBeenCalled()
      expect(deps.memory.has(KEY)).toBe(true)

      flow.retry()
      expect(flow.getState()).toEqual({ kind: 'connecting', lost: false })
      expect(deps.ws.connectGuest).toHaveBeenCalledTimes(2)
      expect(deps.ws.connectGuest).toHaveBeenLastCalledWith(SESSION.guest_token)
      expect(deps.createSession).toHaveBeenCalledTimes(1)
      await flush()
      deps.ws.setStatus({ kind: 'open' })
      expect(kind(flow)).toBe('call')
    },
  )

  it('связь вернулась — снова «подключаемся», потом звонок', async () => {
    const { deps, flow } = setup()
    await submitAndWait(flow)
    deps.ws.setStatus({ kind: 'reconnecting', attempt: 2, nextAt: 5 })
    expect(flow.getState()).toEqual({ kind: 'connecting', lost: true })
    deps.ws.setStatus({ kind: 'connecting' })
    expect(flow.getState()).toEqual({ kind: 'connecting', lost: false })
    deps.ws.setStatus({ kind: 'open' })
    expect(kind(flow)).toBe('call')
  })

  it('«Назад» без связи — соединение закрыто, сессия забыта, форма с тем же именем', async () => {
    const { deps, flow } = setup()
    await submitAndWait(flow, 'Катя')
    deps.ws.setStatus({ kind: 'offline' })
    flow.back()
    expect(deps.ws.disconnect).toHaveBeenCalled()
    expect(deps.controllers[0]!.dispose).toHaveBeenCalled()
    expect(deps.memory.has(KEY)).toBe(false)
    await flush()
    expect(flow.getState()).toMatchObject({ kind: 'entry', name: 'Катя' })
  })

  it('после входа в звонок таймаут не срабатывает', async () => {
    vi.useFakeTimers()
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    vi.advanceTimersByTime(CONNECT_TIMEOUT_MS * 2)
    expect(kind(flow)).toBe('call')
  })

  it('поздний контроллер после таймаута освобождается и ошибку не меняет', async () => {
    vi.useFakeTimers()
    let resolve!: () => void
    const { deps, flow } = setup((d) => {
      const create = d.createController
      d.createController = (input) =>
        new Promise((r) => {
          resolve = () => void create(input).then(r)
        })
    })
    await submitAndWait(flow)
    vi.advanceTimersByTime(CONNECT_TIMEOUT_MS)
    expect(flow.getState()).toEqual({ kind: 'error', error: 'network', retryAt: null })
    resolve()
    await flush()
    expect(flow.getState()).toEqual({ kind: 'error', error: 'network', retryAt: null })
    expect(deps.controllers[0]!.dispose).toHaveBeenCalled()
  })

  it('«Войти заново» с ошибки — сессия забыта, форма с тем же именем', async () => {
    const { deps, flow } = setup()
    deps.createController = vi.fn<typeof deps.createController>().mockRejectedValue(new Error('x'))
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    await submitAndWait(flow, 'Катя')
    expect(kind(flow)).toBe('error')
    expect(flow.hasSession()).toBe(true)
    flow.back()
    expect(flow.hasSession()).toBe(false)
    await flush()
    expect(flow.getState()).toMatchObject({ kind: 'entry', name: 'Катя' })
  })

  it('сбой контроллера — «Повторить» возвращает в ту же сессию, а не к форме', async () => {
    const { deps, flow } = setup()
    const create = deps.createController
    deps.createController = vi.fn<typeof create>().mockRejectedValueOnce(new Error('chunk'))
    vi.spyOn(console, 'error').mockImplementation(() => undefined)
    await submitAndWait(flow)
    expect(flow.getState()).toEqual({ kind: 'error', error: 'failed', retryAt: null })
    expect(deps.memory.has(KEY)).toBe(true)

    vi.mocked(deps.createController).mockImplementation(create)
    deps.preview.mockClear()
    flow.retry()
    expect(kind(flow)).toBe('connecting')
    expect(deps.ws.connectGuest).toHaveBeenLastCalledWith(SESSION.guest_token)
    await flush()
    deps.ws.setStatus({ kind: 'open' })
    expect(kind(flow)).toBe('call')
    expect(deps.preview).not.toHaveBeenCalled()
    expect(deps.createSession).toHaveBeenCalledTimes(1)
  })
})

describe('GuestFlow: перезагрузка вкладки и размонтирование', () => {
  it('сохранённая сессия — сразу в звонок, без превью и имени', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    flow.stop()
    // Новая «вкладка» после перезагрузки: то же хранилище
    const again = new GuestFlow(LINK, deps)
    deps.preview.mockClear()
    again.start()
    expect(kind(again)).toBe('connecting')
    expect(deps.ws.connectGuest).toHaveBeenLastCalledWith(SESSION.guest_token)
    await flush()
    deps.ws.setStatus({ kind: 'open' })
    expect(kind(again)).toBe('call')
    expect(deps.preview).not.toHaveBeenCalled()
    again.stop()
  })

  it('stop() закрывает соединение и контроллер, токен остаётся', async () => {
    const { deps, flow } = setup()
    await enterCall(flow, deps)
    flow.stop()
    expect(deps.ws.disconnect).toHaveBeenCalled()
    expect(deps.controllers[0]!.dispose).toHaveBeenCalled()
    expect(deps.memory.has(KEY)).toBe(true)
  })

  it('поздний ответ после stop() состояние не меняет', async () => {
    const { flow } = setup()
    flow.start()
    flow.stop()
    await flush()
    expect(kind(flow)).toBe('checking')
  })
})
