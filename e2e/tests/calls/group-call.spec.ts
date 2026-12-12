import { callControls, joinGroupCall } from '../../fixtures/calls'
import { composer, createGroup, expect, test, type App } from '../../fixtures/test'
import { expectAudioFlowing } from '../../fixtures/webrtc'

/** Группа из трёх, все на странице группы. */
async function trio(app: App) {
  const anna = await app.as('anna')
  const boris = await app.as('boris')
  const vera = await app.as('vera')
  const chatId = await createGroup(anna.page, app.unique('Созвон'), [boris.user, vera.user])
  for (const p of [boris.page, vera.page]) {
    await p.goto(`/chats/${chatId}`)
    await expect(composer(p)).toBeVisible()
  }
  return { anna, boris, vera, chatId }
}

test.describe('звонок группы', () => {
  test('три участника: каждый слышит двух других', async ({ app }) => {
    const { anna, boris, vera } = await trio(app)
    await joinGroupCall(anna.page)
    await joinGroupCall(boris.page)
    await joinGroupCall(vera.page)

    for (const p of [anna.page, boris.page, vera.page]) await expectAudioFlowing(p, 2)

    for (const p of [anna.page, boris.page, vera.page]) {
      await callControls(p).getByRole('button', { name: 'Выйти' }).click()
      await expect(callControls(p)).toHaveCount(0)
    }
  })

  test('гостевая ссылка: создать и отозвать', async ({ app }) => {
    const { anna } = await trio(app)
    await joinGroupCall(anna.page)

    await callControls(anna.page).getByRole('button', { name: 'Пригласить гостя' }).click()
    const dialog = anna.page.getByRole('dialog', { name: 'Пригласить гостя' })
    await dialog.getByRole('button', { name: 'Создать ссылку' }).click()
    const field = dialog.getByRole('textbox')
    await expect(field).toHaveValue(/\/g\/[A-Za-z0-9_-]+$/)
    const token = (await field.inputValue()).split('/g/')[1]

    // Ссылка работает: превью для гостя отдаётся без входа.
    const api = anna.page.context().request
    expect((await api.get(`/api/guest/${token}`)).status()).toBe(200)

    await dialog.getByRole('button', { name: 'Отозвать ссылку' }).click()
    await anna.page
      .getByRole('dialog', { name: 'Отозвать ссылку?' })
      .getByRole('button', { name: 'Отозвать' })
      .click()
    await expect(dialog.getByRole('button', { name: 'Создать ссылку' })).toBeVisible()
    expect((await api.get(`/api/guest/${token}`)).status()).toBe(404)

    await anna.page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()
    await callControls(anna.page).getByRole('button', { name: 'Выйти' }).click()
  })
})
