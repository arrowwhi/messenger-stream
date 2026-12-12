import { defineConfig, devices } from '@playwright/test'

/**
 * Сквозные тесты: настоящий фронтенд против настоящего бэкенда на локальном стенде
 * (scripts/stand.sh, README.md). Два проекта — две сборки одного сервиса:
 * `chats` — боевая конфигурация (VITE_CALLS_ENABLED=0), `calls` — со звонками.
 *
 * Тесты одного проекта делят пользователей и их чаты, поэтому идут строго по очереди
 * (workers: 1); проекты тоже по очереди — так стабильнее, чем на скорость.
 */
// Порты — те же переменные и значения по умолчанию, что в scripts/stand.sh.
const CHATS_URL = `http://127.0.0.1:${process.env.E2E_CHATS_PORT ?? '18080'}`
const CALLS_URL = `http://127.0.0.1:${process.env.E2E_CALLS_PORT ?? '18081'}`

/** Аргументы Chromium для звонков: поддельные камера/микрофон без запроса разрешения. */
const MEDIA_ARGS = [
  '--use-fake-device-for-media-stream',
  '--use-fake-ui-for-media-stream',
  // Показ экрана без системного выбора источника (headless: см. tests/calls/screen-share.spec.ts).
  '--enable-usermedia-screen-capturing',
  '--auto-select-desktop-capture-source=Entire screen',
  '--auto-accept-this-tab-capture',
  // Звук без жеста пользователя (у принимающей стороны play() зовётся из события).
  '--autoplay-policy=no-user-gesture-required',
]

export default defineConfig({
  testDir: './tests',
  outputDir: './test-results',
  fullyParallel: false,
  workers: 1,
  forbidOnly: !!process.env.CI,
  retries: 0,
  timeout: 60_000,
  expect: { timeout: 10_000 },
  reporter: [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]],
  globalSetup: './fixtures/global-setup.ts',
  globalTeardown: './fixtures/global-teardown.ts',
  use: {
    ...devices['Desktop Chrome'],
    viewport: { width: 1280, height: 800 },
    locale: 'ru-RU',
    timezoneId: 'Europe/Moscow',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    actionTimeout: 10_000,
  },
  projects: [
    {
      name: 'chats',
      testDir: './tests/chats',
      use: { baseURL: CHATS_URL },
    },
    {
      name: 'calls',
      testDir: './tests/calls',
      use: {
        baseURL: CALLS_URL,
        permissions: ['microphone', 'camera'],
        launchOptions: { args: MEDIA_ARGS },
      },
    },
  ],
})
