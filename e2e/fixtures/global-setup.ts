import { execFileSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { chromium, expect, type FullConfig } from '@playwright/test'
import { PROJECTS, ROOT, readStandEnv, reuseStand, stand, type ProjectName } from './stand'
import { makeUsers, storageStatePath, USER_KEYS, type RunData, type TestUser } from './users'

/**
 * Перед прогоном: стенд (если не поднят снаружи), пользователи через `admin create-user`
 * и вход каждого через UI один раз — сохраняется storageState во временной папке прогона.
 */
export default async function globalSetup(_config: FullConfig): Promise<void> {
  if (!reuseStand()) stand('up')
  const dir = mkdtempSync(join(process.env.TMPDIR ?? tmpdir(), 'stream-e2e-run-'))
  // Воркеры Playwright стартуют после globalSetup и наследуют окружение.
  process.env.E2E_RUN_DIR = dir
  try {
    await prepare(dir)
  } catch (e) {
    // Упавшая подготовка: не оставлять контейнер, серверы и пароли.
    rmSync(dir, { recursive: true, force: true })
    if (!reuseStand()) stand('down')
    throw e
  }
}

async function prepare(dir: string): Promise<void> {
  const env = readStandEnv()

  const suffix = randomBytes(3).toString('hex')
  const data: RunData = { suffix, users: { chats: makeUsers(suffix), calls: makeUsers(suffix) } }
  writeFileSync(join(dir, 'users.json'), JSON.stringify(data), { mode: 0o600 })

  for (const project of PROJECTS) {
    for (const key of USER_KEYS) createUser(project, env.dsns[project], data.users[project][key])
  }

  const browser = await chromium.launch()
  try {
    for (const project of PROJECTS) {
      for (const key of USER_KEYS) {
        const user = data.users[project][key]
        const context = await browser.newContext({ baseURL: env.urls[project], locale: 'ru-RU' })
        const page = await context.newPage()
        await page.goto('/login')
        await page.getByLabel('Логин').fill(user.login)
        await page.getByLabel('Пароль', { exact: true }).fill(user.password)
        await page.getByRole('button', { name: 'Войти' }).click()
        await expect(page).toHaveURL(/\/chats/, { timeout: 15_000 })
        await context.storageState({ path: storageStatePath(project, key) })
        await context.close()
      }
    }
  } finally {
    await browser.close()
  }
}

/** Пользователь через консольную команду; пароль — одной строкой stdin, не аргументом. */
function createUser(project: ProjectName, dsn: string, user: TestUser): void {
  execFileSync(
    join(ROOT, 'bin', `e2e-${project}`),
    ['-env=', 'admin', 'create-user', '-login', user.login, '-name', user.name],
    {
      input: `${user.password}\n`,
      env: {
        PATH: process.env.PATH ?? '',
        HOME: process.env.HOME ?? '',
        APP_ENV: 'dev',
        POSTGRES_DSN: dsn,
      },
      stdio: ['pipe', 'ignore', 'inherit'],
    },
  )
}
