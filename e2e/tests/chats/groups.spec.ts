import type { Page } from '@playwright/test'
import type { TestUser } from '../../fixtures/users'
import {
  chatRow,
  conversationTitle,
  createGroup,
  expect,
  selectUser,
  message,
  sendMessage,
  test,
} from '../../fixtures/test'

/** Открыть сведения о группе (правая панель). */
async function openInfo(page: Page) {
  await page.getByRole('button', { name: 'Информация о чате' }).click()
  const pane = page.getByRole('region', { name: 'Информация о чате' })
  await expect(pane.getByRole('list', { name: 'Участники' })).toBeVisible()
  return pane
}

async function removeMember(page: Page, member: TestUser) {
  const pane = page.getByRole('region', { name: 'Информация о чате' })
  await pane.getByRole('button', { name: `Ещё: ${member.name}` }).click()
  await page.getByRole('menuitem', { name: 'Удалить из группы' }).click()
  await page
    .getByRole('dialog', { name: 'Удалить из группы?' })
    .getByRole('button', { name: 'Удалить' })
    .click()
  await expect(pane.getByRole('list', { name: 'Участники' })).not.toContainText(member.name)
}

test.describe('группы', () => {
  test('создание группы: участник видит её и переписку', async ({ app }) => {
    const anna = await app.as('anna')
    const boris = await app.as('boris')
    const title = app.unique('Поход')
    await createGroup(anna.page, title, [boris.user])

    await expect(chatRow(boris.page, title)).toBeVisible()
    const text = app.unique('Берём палатку')
    await sendMessage(anna.page, text)
    await chatRow(boris.page, title).click()
    await expect(message(boris.page, text)).toBeVisible()
  })

  test('добавление и удаление участника видно у участника', async ({ app }) => {
    const anna = await app.as('anna')
    const vera = await app.as('vera')
    const title = app.unique('Книжный клуб')
    const chatId = await createGroup(anna.page, title, [app.users.boris])

    const pane = await openInfo(anna.page)
    await pane.getByRole('button', { name: 'Добавить участников' }).click()
    const add = anna.page.getByRole('dialog', { name: 'Добавить участников' })
    await add.getByLabel('Поиск по имени или логину').fill(vera.user.login)
    await selectUser(add, vera.user)
    await add.getByRole('button', { name: 'Добавить (1)' }).click()
    await expect(pane.getByRole('list', { name: 'Участники' })).toContainText(vera.user.name)

    // Вера видит группу в списке без перезагрузки и открывает её.
    await expect(chatRow(vera.page, title)).toBeVisible()
    await chatRow(vera.page, title).click()
    await expect(conversationTitle(vera.page)).toHaveText(title)

    await removeMember(anna.page, vera.user)
    // У удалённой группа пропадает из списка, открытая переписка становится недоступной.
    await expect(chatRow(vera.page, title)).toHaveCount(0)
    await expect(vera.page.getByRole('heading', { name: 'Чат недоступен' })).toBeVisible()
    await vera.page.goto(`/chats/${chatId}`)
    await expect(vera.page.getByRole('heading', { name: 'Чат недоступен' })).toBeVisible()
  })

  test('единственный владелец выходит — группа удаляется', async ({ app }) => {
    const anna = await app.as('anna')
    const boris = await app.as('boris')
    const title = app.unique('Временная')
    const chatId = await createGroup(anna.page, title, [boris.user])
    await expect(chatRow(boris.page, title)).toBeVisible()

    const pane = await openInfo(anna.page)
    // Пока в группе есть другие, владелец выйти не может — только передать группу.
    await expect(
      pane.getByText('Чтобы покинуть группу, сначала передайте её другому участнику'),
    ).toBeVisible()
    await expect(
      pane.getByRole('button', { name: /Покинуть группу|Выйти и удалить группу/ }),
    ).toHaveCount(0)

    await removeMember(anna.page, boris.user)
    await expect(chatRow(boris.page, title)).toHaveCount(0)

    await pane.getByRole('button', { name: 'Выйти и удалить группу' }).click()
    await anna.page
      .getByRole('dialog', { name: 'Удалить группу?' })
      .getByRole('button', { name: 'Выйти и удалить' })
      .click()

    await expect(chatRow(anna.page, title)).toHaveCount(0)
    await anna.page.goto(`/chats/${chatId}`)
    await expect(anna.page.getByRole('heading', { name: 'Чат недоступен' })).toBeVisible()
    await boris.page.goto(`/chats/${chatId}`)
    await expect(boris.page.getByRole('heading', { name: 'Чат недоступен' })).toBeVisible()
  })
})
