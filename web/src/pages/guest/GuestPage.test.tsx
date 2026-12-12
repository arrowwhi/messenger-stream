// @vitest-environment jsdom
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/api'
import { useCallUi } from '@/features/call/model'
import { MockCallController } from '@/features/call/mock/MockCallController'
import { guestCallSnapshot } from '@/features/guest'
import { PREVIEW, fakeDeps, type FakeDeps } from '@/features/guest/model/testing'
import { GuestFlowView } from './GuestPage'

const controllers: MockCallController[] = []

function setup(prepare?: (deps: FakeDeps) => void) {
  const deps = fakeDeps()
  prepare?.(deps)
  render(<GuestFlowView token="demo" deps={() => deps} />)
  return deps
}

/** Настоящий подставной контроллер звонка: экраны звонка гостя целиком. */
function withMockController(deps: FakeDeps, latency = 150) {
  deps.createController = async (input) => {
    const controller = new MockCallController(guestCallSnapshot(input), { latency })
    controllers.push(controller)
    return controller
  }
}

afterEach(() => {
  controllers.splice(0).forEach((c) => c.dispose())
  act(() => useCallUi.getState().reset())
})

describe('GuestPage: проверка ссылки', () => {
  it('пока проверяем — экран ожидания, потом вход F2 с группой и участниками', async () => {
    setup()
    expect(screen.getByRole('status', { name: 'Проверяем ссылку' })).toBeTruthy()
    expect(await screen.findByRole('heading', { name: 'Вас приглашают в звонок' })).toBeTruthy()
    expect(screen.getByText(PREVIEW.chat_title)).toBeTruthy()
    expect(screen.getByText(/Сейчас в звонке: 3/)).toBeTruthy()
    expect(screen.getByText('Анна Смирнова, Олег Ким и Маша Петрова')).toBeTruthy()
    expect(screen.getByText('Свободно 2 места из 5')).toBeTruthy()
    expect(screen.getByText('Участники увидят ваше имя и IP-адрес')).toBeTruthy()
  })

  it('ссылка отозвана или звонок закончился — одна ошибка без повтора', async () => {
    setup((d) => d.preview.mockRejectedValue(new ApiError(404, 'guest_link_invalid', 'x')))
    expect(await screen.findByRole('heading', { name: 'Ссылка не работает' })).toBeTruthy()
    expect(screen.getByText(/закончился, ссылку отозвали/)).toBeTruthy()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('комната полна — «Попробовать снова» проверяет заново', async () => {
    const deps = setup((d) => d.preview.mockResolvedValueOnce({ ...PREVIEW, count: 5 }))
    expect(await screen.findByRole('heading', { name: 'Комната заполнена' })).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Попробовать снова' }))
    expect(await screen.findByRole('heading', { name: 'Вас приглашают в звонок' })).toBeTruthy()
    expect(deps.preview).toHaveBeenCalledTimes(2)
  })

  it('нет сети — «Повторить»', async () => {
    setup((d) => d.preview.mockRejectedValueOnce(new ApiError(0, 'network', 'x')))
    expect(await screen.findByRole('heading', { name: 'Нет соединения с сервером' })).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Повторить' }))
    expect(await screen.findByRole('heading', { name: 'Вас приглашают в звонок' })).toBeTruthy()
  })

  it('429 — «Слишком много попыток», повтор неактивен до конца паузы', async () => {
    setup((d) =>
      d.preview.mockRejectedValueOnce(new ApiError(429, 'rate_limited', 'x', { retryAfter: 45 })),
    )
    expect(await screen.findByRole('heading', { name: 'Слишком много попыток' })).toBeTruthy()
    expect(screen.getByText(/Попробуйте через 45/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Повторить' }).hasAttribute('disabled')).toBe(true)
  })
})

describe('GuestPage: имя', () => {
  it('пустое имя — кнопка неактивна; длинное — ошибка сразу', async () => {
    setup()
    const button = await screen.findByRole('button', { name: 'Войти в звонок' })
    expect(button.hasAttribute('disabled')).toBe(true)
    const field = screen.getByLabelText('Ваше имя')
    await userEvent.type(field, '   ')
    expect(button.hasAttribute('disabled')).toBe(true)
    await userEvent.clear(field)
    await userEvent.type(field, 'к'.repeat(33))
    expect(screen.getByText('Не длиннее 32 символов')).toBeTruthy()
    expect(field.getAttribute('aria-invalid')).toBe('true')
    expect(button.hasAttribute('disabled')).toBe(true)
  })

  it('422 от сервера — ошибка у поля, пропадает при правке имени', async () => {
    const deps = setup((d) =>
      d.createSession.mockRejectedValueOnce(
        new ApiError(422, 'validation_failed', 'x', { fields: { name: 'invalid' } }),
      ),
    )
    const field = await screen.findByLabelText('Ваше имя')
    await userEvent.type(field, 'Катя{Enter}')
    expect(await screen.findByText('Недопустимое имя')).toBeTruthy()
    expect(deps.createSession).toHaveBeenCalledWith('demo', 'Катя', expect.any(AbortSignal))
    await userEvent.type(field, '!')
    expect(screen.queryByText('Недопустимое имя')).toBeNull()
  })

  it('нет сети при входе — баннер над кнопкой, форма остаётся', async () => {
    setup((d) => d.createSession.mockRejectedValueOnce(new ApiError(0, 'network', 'x')))
    await userEvent.type(await screen.findByLabelText('Ваше имя'), 'Катя{Enter}')
    expect((await screen.findByRole('alert')).textContent).toMatch(/Нет соединения с сервером/)
    expect(screen.getByRole('button', { name: 'Войти в звонок' })).toBeTruthy()
  })

  it('409 при входе — «Комната заполнена»', async () => {
    setup((d) => d.createSession.mockRejectedValueOnce(new ApiError(409, 'room_full', 'x')))
    await userEvent.type(await screen.findByLabelText('Ваше имя'), 'Катя{Enter}')
    expect(await screen.findByRole('heading', { name: 'Комната заполнена' })).toBeTruthy()
  })
})

describe('GuestPage: звонок', () => {
  it('вход → проверка микрофона → звонок гостя с чатом → «Выйти» → итог', async () => {
    const user = userEvent.setup()
    const deps = setup((d) => withMockController(d))
    await user.type(await screen.findByLabelText('Ваше имя'), 'Катя{Enter}')
    expect(await screen.findByRole('status', { name: 'Подключаемся к звонку' })).toBeTruthy()
    act(() => deps.ws.setStatus({ kind: 'open' }))

    // E8 у гостя: «Назад» вместо «Отмена»
    expect(await screen.findByText('Разрешите доступ к микрофону')).toBeTruthy()
    expect(screen.getAllByRole('button', { name: 'Назад' }).length).toBeGreaterThan(0)

    const controls = await screen.findByRole('group', { name: 'Управление звонком' })
    // Гость: без показа экрана, гостевой ссылки и сворачивания
    expect(within(controls).queryByRole('button', { name: 'Показ экрана' })).toBeNull()
    expect(within(controls).queryByRole('button', { name: 'Пригласить гостя' })).toBeNull()
    expect(within(controls).queryByRole('button', { name: 'Свернуть звонок' })).toBeNull()

    // Чат звонка виден гостю, отправка работает
    await user.click(within(controls).getByRole('button', { name: 'Участники и чат звонка' }))
    await user.click(await screen.findByRole('tab', { name: /Чат звонка/ }))
    const input = await screen.findByRole('textbox', { name: /Сообщение/ })
    await user.type(input, 'Всем привет!{Enter}')
    expect(await screen.findByText('Всем привет!')).toBeTruthy()

    await user.click(within(controls).getByRole('button', { name: 'Выйти' }))
    expect(await screen.findByRole('heading', { name: 'Вы вышли из звонка' })).toBeTruthy()
    expect(screen.getByText('Спасибо, что заглянули')).toBeTruthy()
    expect(deps.memory.size).toBe(0)
    expect(screen.getByRole('button', { name: 'Проверить ссылку ещё раз' })).toBeTruthy()
  })

  it('«Назад» на проверке микрофона — снова форма с введённым именем', async () => {
    const user = userEvent.setup()
    // Разрешение «висит» долго — успеваем нажать «Назад»
    const deps = setup((d) => withMockController(d, 5_000))
    await user.type(await screen.findByLabelText('Ваше имя'), 'Катя{Enter}')
    await screen.findByRole('status', { name: 'Подключаемся к звонку' })
    act(() => deps.ws.setStatus({ kind: 'open' }))
    const [back] = await screen.findAllByRole('button', { name: 'Назад' })
    await user.click(back!)
    const field = await screen.findByLabelText('Ваше имя')
    expect((field as HTMLInputElement).value).toBe('Катя')
    expect(deps.memory.size).toBe(0)
  })

  it('нет связи до ready — «Назад» возвращает к форме', async () => {
    const user = userEvent.setup()
    const deps = setup()
    await user.type(await screen.findByLabelText('Ваше имя'), 'Катя{Enter}')
    await screen.findByRole('status', { name: 'Подключаемся к звонку' })
    expect(screen.queryByRole('button', { name: 'Назад' })).toBeNull()
    act(() => deps.ws.setStatus({ kind: 'reconnecting', attempt: 1, nextAt: null }))
    await screen.findByRole('status', { name: 'Нет связи, пробуем снова' })
    await user.click(screen.getByRole('button', { name: 'Назад' }))
    const field = await screen.findByLabelText('Ваше имя')
    expect((field as HTMLInputElement).value).toBe('Катя')
    expect(deps.ws.disconnect).toHaveBeenCalled()
    expect(deps.memory.size).toBe(0)
  })

  it('сбой открытия звонка — «Повторить» и «Войти заново» к форме', async () => {
    const user = userEvent.setup()
    const deps = setup((d) => {
      d.createController = () => Promise.reject(new Error('chunk'))
    })
    const spy = vi.spyOn(console, 'error').mockImplementation(() => undefined)
    await user.type(await screen.findByLabelText('Ваше имя'), 'Катя{Enter}')
    await screen.findByRole('heading', { name: 'Не удалось открыть звонок' })
    expect(screen.getByRole('button', { name: 'Повторить' })).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Войти заново' }))
    const field = await screen.findByLabelText('Ваше имя')
    expect((field as HTMLInputElement).value).toBe('Катя')
    expect(deps.memory.size).toBe(0)
    spy.mockRestore()
  })

  it('вытеснен другой вкладкой (4409) — понятное сообщение и возврат', async () => {
    const user = userEvent.setup()
    const deps = setup((d) => withMockController(d, 10))
    await user.type(await screen.findByLabelText('Ваше имя'), 'Катя{Enter}')
    await screen.findByRole('status', { name: 'Подключаемся к звонку' })
    act(() => deps.ws.setStatus({ kind: 'open' }))
    await screen.findByRole('group', { name: 'Управление звонком' })
    act(() => deps.ws.setStatus({ kind: 'closed', reason: 'replaced' }))
    expect(
      await screen.findByRole('heading', { name: 'Звонок открыт в другой вкладке' }),
    ).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Вернуться в звонок здесь' }))
    await waitFor(() => expect(deps.ws.connectGuest).toHaveBeenCalledTimes(2))
  })
})
