// @vitest-environment jsdom
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it } from 'vitest'
import { CallProvider, useCallUi } from '@/features/call/model'
import { MockCallController } from '@/features/call/mock/MockCallController'
import { SCENARIOS } from '@/features/call/mock/scenarios'
import { CallControls } from '../CallControls'

function setup(menuOpen: boolean) {
  const scenario = SCENARIOS.find((s) => s.id === 'devices')!
  const controller = new MockCallController(scenario.create(), { latency: 10 })
  useCallUi.setState({ deviceMenuOpen: menuOpen })
  render(
    <CallProvider controller={controller}>
      <CallControls />
    </CallProvider>,
  )
  return controller
}

// Поповер позиционируется (data-side) только при найденном якоре — так видно, что он
// действительно открылся, а не остался в DOM без показа
const popover = () => screen.queryByRole('menu')?.parentElement ?? null

describe('DeviceMenu (десктоп)', () => {
  afterEach(() => act(() => useCallUi.getState().reset()))

  it('открыто сразу при монтировании — поповер показан у капсулы микрофона', () => {
    const controller = setup(true)
    expect(popover()?.dataset.side).toBeDefined()
    controller.dispose()
  })

  it('клик по шеврону открывает, Esc закрывает и возвращает фокус', async () => {
    const controller = setup(false)
    const user = userEvent.setup()
    const chevron = screen.getByRole('button', { name: 'Выбор устройства' })

    await user.click(chevron)
    expect(chevron.getAttribute('aria-expanded')).toBe('true')
    expect(popover()?.dataset.side).toBeDefined()
    // Фокус — на выбранном пункте
    expect(document.activeElement?.getAttribute('aria-checked')).toBe('true')

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('menu')).toBeNull()
    expect(document.activeElement).toBe(chevron)

    await user.keyboard('{Enter}')
    expect(screen.queryByRole('menu')).not.toBeNull()
    controller.dispose()
  })

  it('выбор пункта стрелками и Enter меняет устройство', async () => {
    const controller = setup(true)
    const user = userEvent.setup()
    await user.keyboard('{ArrowDown}{Enter}')
    expect(controller.getSnapshot().mic.selectedId).toBe(
      controller.getSnapshot().mic.devices[1]?.id,
    )
    expect(screen.queryByRole('menu')).toBeNull()
    controller.dispose()
  })
})
