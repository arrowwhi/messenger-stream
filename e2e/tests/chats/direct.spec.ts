import {
  chatRow,
  composer,
  escapeRe,
  feed,
  forceChatLoadRace,
  conversationSubtitle,
  conversationTitle,
  createGroup,
  expect,
  message,
  openDirectChat,
  sendMessage,
  test,
  type App,
} from '../../fixtures/test'

/**
 * Анна и Борис в одном личном чате, оба на его странице. Анна сначала пишет: пустой
 * личный чат собеседнику по ссылке не открывается (дефект D1), а тест не должен зависеть
 * от того, писал ли кто-то в этот чат раньше.
 */
async function directPair(app: App) {
  const anna = await app.as('anna')
  const boris = await app.as('boris')
  const chatId = await openDirectChat(anna.page, boris.user)
  await sendMessage(anna.page, app.unique('Привет'))
  await boris.page.goto(`/chats/${chatId}`)
  await expect(composer(boris.page)).toBeVisible()
  return { anna, boris, chatId }
}

test.describe('личный чат', () => {
  test('сообщение приходит собеседнику в реальном времени', async ({ app }) => {
    const anna = await app.as('anna')
    const boris = await app.as('boris')
    await openDirectChat(anna.page, boris.user)

    const text = app.unique('Привет')
    await sendMessage(anna.page, text)
    await expect(message(anna.page, text)).toBeVisible()

    // Борис на списке чатов: чат и превью появляются без перезагрузки.
    await expect(chatRow(boris.page, anna.user.name)).toContainText(text)
    await chatRow(boris.page, anna.user.name).click()
    await expect(message(boris.page, text)).toBeVisible()

    // Ответное сообщение — в уже открытую переписку Анны.
    const back = app.unique('И тебе')
    await sendMessage(boris.page, back)
    await expect(message(anna.page, back)).toBeVisible()
  })

  test('ответ на сообщение показывает цитату у обоих', async ({ app }) => {
    const { anna, boris } = await directPair(app)
    const original = app.unique('Во сколько встречаемся?')
    await sendMessage(anna.page, original)

    const bubble = message(boris.page, original)
    await bubble.hover()
    await bubble.getByRole('button', { name: 'Ответить' }).click()
    const reply = app.unique('В семь')
    await sendMessage(boris.page, reply)

    for (const page of [boris.page, anna.page]) {
      const replyBubble = message(page, reply)
      await expect(replyBubble).toBeVisible()
      await expect(
        replyBubble.getByRole('button', {
          name: new RegExp(`^Ответ на сообщение .*${escapeRe(original)}`),
        }),
      ).toBeVisible()
    }
  })

  test('реакция видна второму участнику', async ({ app }) => {
    const { anna, boris } = await directPair(app)
    const text = app.unique('Смотри, что нашёл')
    await sendMessage(anna.page, text)

    const bubble = message(boris.page, text)
    await bubble.hover()
    await bubble.getByRole('button', { name: 'Реакция' }).click()
    await boris.page
      .getByRole('dialog', { name: 'Реакции и действия' })
      .getByRole('button', { name: '👍' })
      .click()

    const reactions = message(anna.page, text).getByRole('list', { name: 'Реакции' })
    await expect(reactions).toBeVisible()
    await expect(reactions.getByRole('button', { name: /👍/ })).toBeVisible()
  })

  test('отметка «прочитано» у отправителя после прочтения', async ({ app }) => {
    const anna = await app.as('anna')
    const boris = await app.as('boris')
    const chatId = await openDirectChat(anna.page, boris.user)

    // Борис не в чате — сообщение только отправлено.
    const text = app.unique('Прочитай меня')
    await sendMessage(anna.page, text)
    const mine = message(anna.page, text)
    await expect(mine.getByRole('img', { name: 'Отправлено' })).toBeVisible()

    await boris.page.goto(`/chats/${chatId}`)
    await expect(message(boris.page, text)).toBeVisible()

    await expect(mine.getByRole('img', { name: 'Прочитано' })).toBeVisible({ timeout: 15_000 })
  })

  test('«печатает…» видно собеседнику', async ({ app }) => {
    const { anna, boris } = await directPair(app)
    // Ввод непустого текста шлёт typing не чаще раза в 3 с на чат, подпись гаснет через 5 с.
    // Анна только что писала (directPair), поэтому печатаем дольше 3 с — как живой человек.
    await composer(anna.page).pressSequentially('Сейчас напишу тебе подробно, подожди', {
      delay: 120,
    })
    await expect(conversationSubtitle(boris.page)).toHaveText('печатает…')
  })

  test('собеседник открывает пустой личный чат по ссылке', async ({ app }) => {
    const vera = await app.as('vera')
    const anna = await app.as('anna')
    const chatId = await openDirectChat(vera.page, anna.user)
    // У создателя пустой чат открывается (он есть в его списке чатов).
    await expect(feed(vera.page).getByText('Сообщений пока нет')).toBeVisible()

    // Гонка из дефекта D1 делается предсказуемой (forceChatLoadRace, fixtures/test.ts).
    // Контроль: та же Анна при том же порядке ответов открывает чат, который есть в первой
    // странице её списка (группа от Веры), — придерживание запросов само ничего не ломает.
    const groupTitle = app.unique('Контроль')
    const groupId = await createGroup(vera.page, groupTitle, [anna.user])
    await expect(chatRow(anna.page, groupTitle)).toBeVisible()
    const control = await anna.context.newPage()
    const controlRaced = await forceChatLoadRace(control, groupId)
    await control.goto(`/chats/${groupId}`)
    await controlRaced.played
    await expect(conversationTitle(control)).toHaveText(groupTitle)
    await expect(composer(control)).toBeVisible()
    await control.close()

    const { page } = anna
    const raced = await forceChatLoadRace(page, chatId)
    await page.goto(`/chats/${chatId}`)
    await raced.played

    // Дефект D1 (e2e/README.md, «Известные дефекты»): GET /api/chats/{id} отвечает 200, но экран
    // навсегда остаётся скелетоном — запрос истории не уходит. Ожидаемо падает только это.
    test.fail()
    await expect(feed(page).getByText('Сообщений пока нет')).toBeVisible({ timeout: 10_000 })
    await expect(composer(page)).toBeVisible()
  })
})
