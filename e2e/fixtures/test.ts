import {
  test as base,
  expect,
  type Browser,
  type BrowserContext,
  type Locator,
  type Page,
  type TestInfo,
} from '@playwright/test'
import type { ProjectName } from './stand'
import { runData, storageStatePath, type TestUser, type UserKey } from './users'
import { installPeerConnectionProbe } from './webrtc'

/** Пользователь в своём независимом контексте браузера (свои cookie и localStorage). */
export interface Actor {
  user: TestUser
  context: BrowserContext
  page: Page
}

/**
 * Несколько независимых браузеров в одном тесте: `app.as('anna')` — вошедший пользователь
 * (storageState из globalSetup), `app.anonymous()` — без входа. Контексты закрываются
 * в конце теста.
 */
export class App {
  readonly project: ProjectName
  readonly users: Record<UserKey, TestUser>
  private readonly contexts: BrowserContext[] = []

  constructor(
    private readonly browser: Browser,
    private readonly info: TestInfo,
  ) {
    this.project = info.project.name as ProjectName
    this.users = runData().users[this.project]
  }

  /** Уникальная строка для текстов и названий: тесты делят пользователей и чаты. */
  unique(prefix: string): string {
    return `${prefix} ${Date.now().toString(36)}${Math.floor(Math.random() * 1e4)}`
  }

  async as(key: UserKey, path = '/chats'): Promise<Actor> {
    const context = await this.newContext(storageStatePath(this.project, key))
    const page = await context.newPage()
    await page.goto(path)
    return { user: this.users[key], context, page }
  }

  async anonymous(path = '/login'): Promise<Page> {
    const context = await this.newContext(undefined)
    const page = await context.newPage()
    await page.goto(path)
    return page
  }

  private async newContext(storageState: string | undefined): Promise<BrowserContext> {
    const use = this.info.project.use
    const context = await this.browser.newContext({
      baseURL: use.baseURL,
      locale: 'ru-RU',
      timezoneId: 'Europe/Moscow',
      viewport: { width: 1280, height: 800 },
      permissions: use.permissions,
      storageState,
    })
    if (this.project === 'calls') await installPeerConnectionProbe(context)
    this.contexts.push(context)
    return context
  }

  async close(): Promise<void> {
    await Promise.all(this.contexts.map((c) => c.close().catch(() => undefined)))
  }
}

export const test = base.extend<{ app: App }>({
  app: async ({ browser }, use, testInfo) => {
    const app = new App(browser, testInfo)
    await use(app)
    await app.close()
  },
})

export { expect }

// --- навигация и чаты ---

/** Список чатов слева. */
export const chatList = (page: Page): Locator => page.getByRole('navigation', { name: 'Чаты' })

/** Строка чата в списке: подпись начинается с названия чата. */
export const chatRow = (page: Page, title: string): Locator =>
  chatList(page).getByRole('link', { name: new RegExp(`^${escapeRe(title)}(,|$)`) })

/** «Новый чат» в шапке списка (у пустого списка есть ещё одна такая кнопка). */
export async function openNewChat(page: Page): Promise<void> {
  await page.getByRole('button', { name: 'Новый чат', exact: true }).first().click()
  await expect(page.getByRole('dialog', { name: 'Новый чат' })).toBeVisible()
}

/** Создать группу через «Новый чат» → «Создать группу». Возвращает id чата. */
export async function createGroup(page: Page, title: string, members: TestUser[]): Promise<number> {
  await openNewChat(page)
  await page
    .getByRole('dialog', { name: 'Новый чат' })
    .getByRole('button', { name: 'Создать группу' })
    .click()
  const dialog = page.getByRole('dialog', { name: 'Создание группы' })
  await dialog.getByLabel('Название группы').fill(title)
  for (const m of members) {
    await dialog.getByLabel('Поиск по имени или логину').fill(m.login)
    await selectUser(dialog, m)
  }
  await dialog.getByRole('button', { name: 'Создать', exact: true }).click()
  await expect(page).toHaveURL(/\/chats\/\d+$/)
  await expect(conversationTitle(page)).toHaveText(title)
  return chatIdFromUrl(page)
}

/**
 * Отметить пользователя в списке выбора: строка нажимается целиком (нативный чекбокс
 * в ней визуально скрыт).
 */
export async function selectUser(dialog: Locator, user: TestUser): Promise<void> {
  await dialog.getByText(`@${user.login}`, { exact: true }).click()
  await expect(dialog.getByRole('checkbox', { name: `${user.name}, @${user.login}` })).toBeChecked()
}

/** Открыть (или создать) личный чат с пользователем через «Новый чат». Возвращает id чата. */
export async function openDirectChat(page: Page, peer: TestUser): Promise<number> {
  await openNewChat(page)
  const dialog = page.getByRole('dialog', { name: 'Новый чат' })
  await dialog.getByLabel('Поиск по имени или логину').fill(peer.login)
  await dialog.getByRole('button', { name: new RegExp(`@${escapeRe(peer.login)}`) }).click()
  await expect(page).toHaveURL(/\/chats\/\d+$/)
  await expect(conversationTitle(page)).toHaveText(peer.name)
  return chatIdFromUrl(page)
}

export function chatIdFromUrl(page: Page): number {
  const m = /\/chats\/(\d+)/.exec(page.url())
  if (!m) throw new Error(`not a chat url: ${page.url()}`)
  return Number(m[1])
}

/** Заголовок открытого чата. */
export const conversationTitle = (page: Page): Locator => page.getByRole('heading', { level: 1 })

/** Подпись под заголовком чата («в сети», «печатает…», «был(а) в сети …»). */
export const conversationSubtitle = (page: Page): Locator =>
  page
    .locator('header')
    .filter({ has: conversationTitle(page) })
    .locator('p')

/** Лента сообщений. */
export const feed = (page: Page): Locator => page.getByRole('log', { name: 'Сообщения' })

/** Пузырь сообщения по тексту (атрибут data-mid ставит само приложение). */
export const message = (page: Page, text: string): Locator =>
  feed(page).locator('[data-mid]').filter({ hasText: text })

export const composer = (page: Page): Locator => page.getByRole('textbox', { name: 'Сообщение' })

export async function sendMessage(page: Page, text: string): Promise<void> {
  await composer(page).fill(text)
  await page.getByRole('button', { name: 'Отправить' }).click()
  await expect(composer(page)).toHaveValue('')
}

export function escapeRe(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

/**
 * Делает предсказуемой гонку загрузки чата по прямой ссылке (дефект D1): ответ
 * GET /api/chats/{id} (ensureChat) придерживается, пока страница не получит кадр ready,
 * а список чатов и кадры WebSocket — пока ensureChat не начнёт запрос. Тогда refreshChats
 * по ready застаёт список в loading и зовёт loadFirst, который меняет поколение во время
 * запроса ensureChat. Вызвать до page.goto; `played` выполняется, когда гонка разыграна.
 */
export async function forceChatLoadRace(
  page: Page,
  chatId: number,
): Promise<{ played: Promise<void> }> {
  let ensureSeen!: () => void
  const ensureStarted = new Promise<void>((r) => (ensureSeen = r))
  let readySeen!: () => void
  const readyDelivered = new Promise<void>((r) => (readySeen = r))
  await page.route(`**/api/chats/${chatId}`, async (route) => {
    ensureSeen()
    await readyDelivered
    await route.continue()
  })
  await page.route(/\/api\/chats\?/, async (route) => {
    await ensureStarted
    await readyDelivered
    await route.continue()
  })
  await page.routeWebSocket(/\/ws$/, (ws) => {
    const server = ws.connectToServer()
    ws.onMessage((m) => server.send(m))
    server.onMessage(async (m) => {
      await ensureStarted
      ws.send(m)
      if (typeof m === 'string' && m.includes('"type":"ready"')) {
        setTimeout(readySeen, 300)
      }
    })
  })

  // Не висеть до общего таймаута теста, если гонка не разыгралась: сказать, чего не было.
  const within = (p: Promise<void>, ms: number, message: string) =>
    new Promise<void>((resolve, reject) => {
      const timer = setTimeout(() => reject(new Error(message)), ms)
      p.then(() => {
        clearTimeout(timer)
        resolve()
      })
    })
  const played = within(
    ensureStarted,
    PLAY_TIMEOUT,
    `гонка не разыграна: запроса GET /api/chats/${chatId} не было`,
  ).then(() =>
    within(readyDelivered, PLAY_TIMEOUT, 'гонка не разыграна: кадр ready по /ws не пришёл'),
  )
  // Если тест упадёт раньше, чем дождётся played, отказ по таймеру не должен остаться
  // необработанным (и приписаться следующему тесту). Сам played для await не меняется.
  played.catch(() => {})
  // Объект, а не промис: await асинхронной функции развернул бы вложенный промис.
  return { played }
}

/** Сколько ждать каждого шага гонки forceChatLoadRace. */
const PLAY_TIMEOUT = 15_000
