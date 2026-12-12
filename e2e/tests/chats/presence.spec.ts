import {
  chatRow,
  conversationSubtitle,
  expect,
  openDirectChat,
  sendMessage,
  test,
} from '../../fixtures/test'

test.describe('присутствие', () => {
  test('«в сети» сменяется на «был(а) в сети», когда собеседник уходит', async ({ app }) => {
    // Сервер объявляет уход после паузы 30 с (docs/ARCHITECTURE.md §6).
    test.setTimeout(120_000)
    const anna = await app.as('anna')
    const boris = await app.as('boris')
    await openDirectChat(anna.page, boris.user)
    // Статусы видны тем, у кого есть общий чат с перепиской.
    await sendMessage(anna.page, app.unique('Ты тут?'))

    await expect(conversationSubtitle(anna.page)).toHaveText('в сети', { timeout: 15_000 })
    await expect(chatRow(anna.page, boris.user.name)).toHaveAccessibleName(/, в сети,/)

    await boris.context.close()
    await expect(conversationSubtitle(anna.page)).toHaveText(/^был\(а\) в сети/, {
      timeout: 60_000,
    })
    await expect(chatRow(anna.page, boris.user.name)).not.toHaveAccessibleName(/, в сети,/)
  })
})
