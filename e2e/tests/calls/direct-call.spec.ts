import {
  acceptCall,
  callButton,
  callControls,
  incomingCall,
  micButton,
  outgoingCall,
  outgoingStatus,
  startDirectCall,
} from '../../fixtures/calls'
import {
  composer,
  expect,
  feed,
  openDirectChat,
  sendMessage,
  test,
  type Actor,
  type App,
} from '../../fixtures/test'
import { expectAudioFlowing, outgoingMicEnabled, totalInboundEnergy } from '../../fixtures/webrtc'

/**
 * Анна открывает личный чат с Борисом и пишет в него (пустой личный чат собеседнику
 * по ссылке не открывается — дефект D1, e2e/README.md), Борис открывает
 * тот же чат.
 */
async function pair(app: App) {
  const a = await app.as('anna')
  const b = await app.as('boris')
  const chatId = await openDirectChat(a.page, b.user)
  await sendMessage(a.page, app.unique('Созвонимся?'))
  await b.page.goto(`/chats/${chatId}`)
  await expect(composer(b.page)).toBeVisible()
  return { a, b, chatId }
}

/** Звонок принят, звук идёт в обе стороны. */
async function connect(a: Actor, b: Actor) {
  await startDirectCall(a.page, b.user.name)
  await acceptCall(b.page, a.user.name)
  await expect(callControls(a.page)).toBeVisible()
  await expectAudioFlowing(a.page, 1)
  await expectAudioFlowing(b.page, 1)
}

async function hangUp(page: Actor['page']) {
  await callControls(page).getByRole('button', { name: 'Завершить' }).click()
  await expect(callControls(page)).toHaveCount(0)
}

test.describe('личный звонок', () => {
  test('вызов, принятие, звук в обе стороны, завершение и запись в чате', async ({ app }) => {
    const { a: anna, b: boris } = await pair(app)
    await connect(anna, boris)

    await hangUp(anna.page)
    await expect(callControls(boris.page)).toHaveCount(0)
    // Состоявшийся разговор — системная запись «Звонок · …» у обоих.
    for (const page of [anna.page, boris.page]) {
      await expect(
        feed(page)
          .getByText(/^Звонок · /)
          .last(),
      ).toBeVisible()
    }
  })

  test('отклонение вызова', async ({ app }) => {
    const { a: anna, b: boris } = await pair(app)
    await startDirectCall(anna.page, boris.user.name)
    const card = incomingCall(boris.page, anna.user.name)
    await expect(card).toBeVisible()
    await card.getByRole('button', { name: 'Отклонить' }).click()

    await expect(outgoingStatus(anna.page, boris.user.name)).toHaveText('Звонок отклонён')
    await expect(card).toHaveCount(0)
    // Итог вызова занимает место переписки, пока его не закрыли.
    await outgoingCall(anna.page, boris.user.name).getByRole('button', { name: 'Закрыть' }).click()
    await expect(
      feed(anna.page)
        .getByText(/^Исходящий звонок · /)
        .last(),
    ).toBeVisible()
    await expect(feed(boris.page).getByText('Пропущенный звонок').last()).toBeVisible()
  })

  test('нет ответа через 45 секунд', async ({ app }) => {
    // Таймаут вызова на сервере — 45 с (+ до 2 с тикера).
    test.setTimeout(120_000)
    const { a: anna, b: boris } = await pair(app)
    await startDirectCall(anna.page, boris.user.name)
    await expect(incomingCall(boris.page, anna.user.name)).toBeVisible()

    await expect(outgoingStatus(anna.page, boris.user.name)).toHaveText('Нет ответа', {
      timeout: 60_000,
    })
    await expect(incomingCall(boris.page, anna.user.name)).toHaveCount(0)
    await expect(feed(boris.page).getByText('Пропущенный звонок').last()).toBeVisible()
  })

  test('«абонент занят»: у вызываемого уже есть неотвеченный вызов', async ({ app }) => {
    // Сервер считает занятым того, у кого идёт неотвеченный вызов (docs/ARCHITECTURE.md §7,
    // «Личный вызов»); активный разговор занятостью не считается — см. следующий тест.
    const { a: anna, b: boris } = await pair(app)
    const vera = await app.as('vera')
    const veraChatId = await openDirectChat(vera.page, boris.user)

    await startDirectCall(anna.page, boris.user.name)
    await expect(incomingCall(boris.page, anna.user.name)).toBeVisible()
    // Сообщения чата Веры и Бориса до вызова: «занято» ищем только среди новых.
    type ApiMessage = { id: number; system: { event: string; reason?: string } | null }
    const messagesOf = async () => {
      const res = await vera.page.request.get(`/api/chats/${veraChatId}/messages?limit=20`)
      expect(res.ok()).toBe(true)
      return ((await res.json()) as { items: ApiMessage[] }).items
    }
    const lastIdBefore = Math.max(0, ...(await messagesOf()).map((m) => m.id))
    try {
      const button = callButton(vera.page, 'Позвонить')
      await expect(button).toBeEnabled({ timeout: 20_000 })
      await button.click()
      // Сервер отработал «занято»: новое сообщение call_missed {busy} в чате звонящего
      // (по API: переписку у Веры закрывает карточка вызова).
      await expect
        .poll(async () =>
          (await messagesOf()).some(
            (m) =>
              m.id > lastIdBefore &&
              m.system?.event === 'call_missed' &&
              m.system.reason === 'busy',
          ),
        )
        .toBe(true)
      // Бывший дефект D2 (исправлен в #49): call.ended {busy} приходит раньше ack {call_id},
      // адаптер звонка теперь сопоставляет его с вызовом по chat_id.
      await expect(outgoingStatus(vera.page, boris.user.name)).toHaveText('Абонент занят')
    } finally {
      // Не оставлять неотвеченный вызов следующим тестам.
      await anna.page.getByRole('button', { name: 'Отменить' }).click()
      await expect(incomingCall(boris.page, anna.user.name)).toHaveCount(0)
    }
  })

  test('вызов тому, кто уже разговаривает: входящий поверх звонка', async ({ app }) => {
    const { a: anna, b: boris } = await pair(app)
    await connect(anna, boris)

    const vera = await app.as('vera')
    await openDirectChat(vera.page, anna.user)
    await startDirectCall(vera.page, anna.user.name)

    // У Анны — тост поверх идущего звонка, звонок не прерывается.
    const toast = incomingCall(anna.page, vera.user.name)
    await expect(toast).toBeVisible()
    await expect(
      toast.getByRole('button', { name: 'Принять (текущий звонок завершится)' }),
    ).toBeVisible()
    await toast.getByRole('button', { name: 'Отклонить' }).click()
    await expect(outgoingStatus(vera.page, anna.user.name)).toHaveText('Звонок отклонён')
    await expect(callControls(anna.page)).toBeVisible()
    await expectAudioFlowing(boris.page, 1)

    await hangUp(anna.page)
  })

  test('выключение микрофона: кнопка, трек и тишина у собеседника', async ({ app }) => {
    const { a: anna, b: boris } = await pair(app)
    await connect(anna, boris)

    const mic = micButton(anna.page)
    await expect(mic).toHaveAttribute('aria-pressed', 'true')
    await mic.click()
    await expect(mic).toHaveAttribute('aria-pressed', 'false')
    // Отправитель: трек микрофона выключен (engine: track.enabled = false).
    await expect.poll(() => outgoingMicEnabled(anna.page)).toEqual([false])
    // Собеседник: пакеты могут идти (тишина), но энергия звука перестаёт расти.
    // Плитка у собеседника показывает «Микрофон выключен».
    await expect(boris.page.getByRole('img', { name: 'Микрофон выключен' })).toBeVisible()
    await boris.page.waitForTimeout(1_000)
    const before = await totalInboundEnergy(boris.page)
    await boris.page.waitForTimeout(2_000)
    const muted = (await totalInboundEnergy(boris.page)) - before
    expect(muted).toBeLessThan(1e-4)

    await mic.click()
    await expect(mic).toHaveAttribute('aria-pressed', 'true')
    await expect.poll(() => outgoingMicEnabled(anna.page)).toEqual([true])
    await expect
      .poll(async () => {
        const start = await totalInboundEnergy(boris.page)
        await boris.page.waitForTimeout(1_000)
        return (await totalInboundEnergy(boris.page)) - start
      })
      .toBeGreaterThan(1e-4)

    await hangUp(anna.page)
  })
})
