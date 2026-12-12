// @vitest-environment jsdom
// Вне каркаса поверхность рисует только CallHost, модальные окна и карточку входящего:
// итоги звонка в документ под каркасом не попадают, а закрытая карточка D1 не возвращается.
import { act, cleanup, fireEvent, render, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { resetCallEntry, useCallEntry } from '@/features/call-entry'
import { MockCallController } from '@/features/call/mock/MockCallController'
import { SCENARIOS } from '@/features/call/mock/scenarios'
import { CallProvider, useCallUi, type CallSnapshot } from '@/features/call/model'
import { CallSurface, type CallSurfaceController } from './CallSurface'

/** Контроллер со снимком, который тест меняет сам (как адаптер движка). */
function controllable(scenarioId: string) {
  const scenario = SCENARIOS.find((s) => s.id === scenarioId)
  if (!scenario) throw new Error(`Нет сценария ${scenarioId}`)
  let snapshot = scenario.create()
  const listeners = new Set<() => void>()
  const mock = new MockCallController(snapshot)
  const controller: CallSurfaceController = {
    getSnapshot: () => snapshot,
    subscribe: (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    onEvent: () => () => undefined,
    actions: mock.actions,
    incoming: null,
  }
  const set = (patch: Partial<CallSnapshot>) =>
    act(() => {
      snapshot = { ...snapshot, ...patch }
      listeners.forEach((listener) => listener())
    })
  return { controller, set, dispose: () => mock.dispose() }
}

function mount(scenarioId: string) {
  const c = controllable(scenarioId)
  const view = render(
    <CallProvider controller={c.controller}>
      <CallSurface controller={c.controller} />
    </CallProvider>,
  )
  return { ...c, view }
}

describe('CallSurface', () => {
  afterEach(() => {
    cleanup()
    act(() => {
      resetCallEntry()
      useCallUi.getState().reset()
    })
  })

  it('звонок завершён: ни в слоте, ни под каркасом страницы итога нет', () => {
    const { set, view, dispose } = mount('call-3')
    expect(useCallEntry.getState().stage).not.toBeNull()
    set({ phase: 'ended', endReason: 'ended' })
    expect(useCallEntry.getState().stage).toBeNull()
    expect(within(view.container).queryByText('Вернуться к чату')).toBeNull()
    expect(view.container.textContent).not.toContain('Звонок завершён')
    dispose()
  })

  it('итог D1: карточка в слоте, после «Закрыть» не появляется нигде', () => {
    const { set, view, dispose } = mount('ended')
    set({ phase: 'ringing', endReason: null, kind: 'direct' })
    set({ phase: 'ended', endReason: 'declined' })
    const stage = useCallEntry.getState().stage
    expect(stage).not.toBeNull()
    // Под каркасом итога нет — он только в слоте
    expect(within(view.container).queryByText('Позвонить ещё раз')).toBeNull()
    const slot = render(<>{stage}</>)
    fireEvent.click(within(slot.container).getByText('Закрыть'))
    expect(useCallEntry.getState().stage).toBeNull()
    const outside = within(view.container)
    expect(outside.queryByText('Позвонить ещё раз')).toBeNull()
    expect(outside.queryByText('Закрыть')).toBeNull()
    dispose()
  })
})
