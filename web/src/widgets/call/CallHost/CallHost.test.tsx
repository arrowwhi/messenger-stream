// @vitest-environment jsdom
import { act, render } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CallProvider, useCallUi } from '@/features/call/model'
import { MockCallController } from '@/features/call/mock/MockCallController'
import { SCENARIOS } from '@/features/call/mock/scenarios'
import { toast } from '@/shared/ui'
import { CallHost } from './CallHost'

function setup(id: string) {
  const scenario = SCENARIOS.find((s) => s.id === id)
  if (!scenario) throw new Error(`Нет сценария ${id}`)
  const controller = new MockCallController(scenario.create(), { latency: 10 })
  const view = render(
    <CallProvider controller={controller}>
      <CallHost />
    </CallProvider>,
  )
  return { controller, view }
}

describe('CallHost', () => {
  let controller: MockCallController
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => {
    controller.dispose()
    act(() => useCallUi.getState().reset())
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('повторный вход в тот же звонок — интерфейс с чистого листа', () => {
    ;({ controller } = setup('call-3'))
    act(() => useCallUi.setState({ collapsed: true, panel: 'participants' }))

    act(() => controller.actions.leave())
    expect(controller.getSnapshot().phase).toBe('ended')
    // callId у комнаты тот же, сброс — по переходу ended → preparing
    const callId = controller.getSnapshot().callId
    act(() => controller.actions.join({ chatId: 20 }))
    expect(controller.getSnapshot().callId).toBe(callId)
    expect(controller.getSnapshot().phase).toBe('preparing')
    expect(useCallUi.getState().collapsed).toBe(false)
    expect(useCallUi.getState().panel).toBeNull()
  })

  it('исходящий личный вызов (ended → ringing) — интерфейс с чистого листа', () => {
    // У подставного контроллера нет исходящего вызова — снимок меняем как движок
    const scenario = SCENARIOS.find((s) => s.id === 'ended')!
    let snapshot = scenario.create()
    const listeners = new Set<() => void>()
    controller = new MockCallController(snapshot)
    const engine = {
      getSnapshot: () => snapshot,
      subscribe: (listener: () => void) => {
        listeners.add(listener)
        return () => listeners.delete(listener)
      },
      onEvent: () => () => undefined,
      actions: controller.actions,
    }
    render(
      <CallProvider controller={engine}>
        <CallHost />
      </CallProvider>,
    )
    act(() => useCallUi.setState({ collapsed: true, panel: 'participants' }))
    act(() => {
      snapshot = { ...snapshot, phase: 'ringing', callId: null }
      listeners.forEach((listener) => listener())
    })
    expect(useCallUi.getState().collapsed).toBe(false)
    expect(useCallUi.getState().panel).toBeNull()
  })

  it('без нового входа состояние интерфейса не сбрасывается', () => {
    ;({ controller } = setup('call-3'))
    act(() => useCallUi.setState({ collapsed: true }))
    act(() => controller.actions.toggleMic())
    expect(useCallUi.getState().collapsed).toBe(true)
  })

  it('выход — тост итога', () => {
    const show = vi.spyOn(toast, 'show')
    ;({ controller } = setup('call-3'))
    act(() => controller.actions.leave())
    expect(show).toHaveBeenCalledWith(expect.objectContaining({ text: 'Вы вышли из звонка' }))
  })

  it('«Микрофон отключён → Выбрать» разворачивает звонок и открывает меню', () => {
    const show = vi.spyOn(toast, 'show')
    ;({ controller } = setup('call-3'))
    act(() => useCallUi.setState({ collapsed: true }))
    act(() => controller.simulateMicDeviceLost())
    const action = show.mock.calls.at(-1)?.[0].action
    expect(action?.label).toBe('Выбрать')
    act(() => action?.onClick())
    expect(useCallUi.getState().collapsed).toBe(false)
    expect(useCallUi.getState().deviceMenuOpen).toBe(true)
  })
})
