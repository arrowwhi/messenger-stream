import { newPassword } from '../../fixtures/users'
import { chatList, expect, openNewChat, test } from '../../fixtures/test'

// Трасса записывает аргументы fill(), то есть пароли стенда: в этих тестах её нет.
test.use({ trace: 'off' })

test.describe('вход и регистрация', () => {
  test('вход через форму открывает список чатов', async ({ app }) => {
    const anna = app.users.anna
    const page = await app.anonymous('/chats')
    // Без сессии приложение отправляет на вход.
    await expect(page).toHaveURL(/\/login/)

    await page.getByLabel('Логин').fill(anna.login)
    await page.getByLabel('Пароль', { exact: true }).fill(anna.password)
    await page.getByRole('button', { name: 'Войти' }).click()

    await expect(page).toHaveURL(/\/chats$/)
    await expect(chatList(page)).toBeVisible()
    await expect(page.getByRole('link', { name: 'Настройки' })).toBeVisible()
  })

  test('неверный пароль — ошибка, вход не выполнен', async ({ app }) => {
    const page = await app.anonymous('/login')
    await page.getByLabel('Логин').fill(app.users.vera.login)
    await page.getByLabel('Пароль', { exact: true }).fill(newPassword())
    await page.getByRole('button', { name: 'Войти' }).click()

    await expect(page.getByText(/неверн/i)).toBeVisible()
    await expect(page).toHaveURL(/\/login/)
  })

  test('приглашение: новый пользователь регистрируется по ссылке и входит в приложение', async ({
    app,
  }) => {
    const { page } = await app.as('anna', '/settings')
    const settings = page.getByRole('dialog', { name: 'Настройки' })
    await settings.getByRole('button', { name: 'Создать приглашение' }).click()

    const created = page.getByRole('dialog', { name: 'Приглашение создано' })
    const link = await created.getByLabel('Ссылка-приглашение').inputValue()
    expect(link).toMatch(/\/register\/[^/]+$/)
    await created.getByRole('button', { name: 'Готово' }).click()

    const login = `newbie_${Date.now().toString(36)}`
    const password = newPassword()
    const guest = await app.anonymous(new URL(link).pathname)
    await guest.getByLabel('Имя').fill('Новенький Тестов')
    await guest.getByLabel('Логин').fill(login)
    await guest.getByLabel('Пароль', { exact: true }).fill(password)
    await guest.getByLabel('Повторите пароль').fill(password)
    await guest.getByRole('button', { name: 'Создать аккаунт' }).click()

    await expect(guest).toHaveURL(/\/chats/)
    await expect(chatList(guest)).toBeVisible()

    // Новичок находит пригласившего и открывает с ним чат.
    await openNewChat(guest)
    const dialog = guest.getByRole('dialog', { name: 'Новый чат' })
    await dialog.getByLabel('Поиск по имени или логину').fill(app.users.anna.login)
    await expect(
      dialog.getByRole('button', { name: new RegExp(`@${app.users.anna.login}`) }),
    ).toBeVisible()
  })
})
