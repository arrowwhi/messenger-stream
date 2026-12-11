// @vitest-environment jsdom
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it } from 'vitest'
import { CallProvider, useCallUi } from '@/features/call/model'
import { MockCallController } from '@/features/call/mock/MockCallController'
import { SCENARIOS } from '@/features/call/mock/scenarios'
import { CallControls } from './CallControls'

function setup(id: string) {
  const scenario = SCENARIOS.find((s) => s.id === id)
  if (!scenario) throw new Error(`Нет сценария ${id}`)
  const controller = new MockCallController(scenario.create(), { latency: 10 })
  render(
    <CallProvider controller={controller}>
      <CallControls />
    </CallProvider>,
  )
  return controller
}

describe('CallControls — клавиатура', () => {
  afterEach(() => act(() => useCallUi.getState().reset()))

  it('все кнопки доступны по Tab, у кнопок-иконок есть подписи', async () => {
    const controller = setup('guest-chat-messages')
    const user = userEvent.setup()

    const order: string[] = []
    for (let i = 0; i < 7; i++) {
      await user.tab()
      const el = document.activeElement as HTMLElement
      order.push(el.getAttribute('aria-label') ?? el.textContent ?? '')
    }
    expect(order).toEqual([
      'Микрофон',
      'Выбор устройства',
      'Показ экрана',
      'Участники и чат звонка',
      'Пригласить гостя',
      'Свернуть звонок',
      'Выйти',
    ])
    controller.dispose()
  })

  it('микрофон переключается с клавиатуры, aria-pressed отражает состояние', async () => {
    const controller = setup('call-3')
    const user = userEvent.setup()
    const mic = screen.getByRole('button', { name: 'Микрофон' })
    expect(mic.getAttribute('aria-pressed')).toBe('true')

    await user.tab()
    expect(document.activeElement).toBe(mic)
    await user.keyboard('{Enter}')
    expect(mic.getAttribute('aria-pressed')).toBe('false')
    expect(controller.getSnapshot().mic.status).toBe('muted')

    await user.keyboard(' ')
    expect(mic.getAttribute('aria-pressed')).toBe('true')
    controller.dispose()
  })

  it('показ экрана с клавиатуры: aria-pressed', async () => {
    const controller = setup('call-3')
    const user = userEvent.setup()
    const share = screen.getByRole('button', { name: 'Показ экрана' })
    share.focus()
    await user.keyboard('{Enter}')
    expect(share.getAttribute('aria-pressed')).toBe('true')
    controller.dispose()
  })

  it('экран показывает другой — кнопка недоступна, с подсказкой', () => {
    const controller = setup('screen-busy')
    const share = screen.getByRole('button', { name: 'Показ экрана' })
    expect(share.getAttribute('aria-disabled')).toBe('true')
    expect(screen.getByRole('tooltip').textContent).toBe('Экран уже показывает Олег')
    controller.dispose()
  })

  it('«Выйти» с клавиатуры завершает звонок', async () => {
    const controller = setup('call-3')
    const user = userEvent.setup()
    screen.getByRole('button', { name: 'Выйти' }).focus()
    await user.keyboard('{Enter}')
    expect(controller.getSnapshot().phase).toBe('ended')
    controller.dispose()
  })
})
