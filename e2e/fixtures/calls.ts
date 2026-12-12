import type { Locator, Page } from '@playwright/test'
import { expect } from './test'

/** Кнопка звонка в шапке чата (неактивна, пока не загрузился чанк звонков). */
export const callButton = (page: Page, name: string | RegExp): Locator =>
  page.locator('header').getByRole('button', { name })

/** Карточка входящего вызова (полноэкранная или тост поверх звонка). */
export const incomingCall = (page: Page, from: string): Locator =>
  page
    .getByRole('dialog', { name: from })
    .or(page.getByRole('alertdialog', { name: from }))
    .filter({ hasText: 'Входящий звонок' })

/** Карточка исходящего вызова и его итога (D1). */
export const outgoingCall = (page: Page, peer: string): Locator =>
  page.getByRole('region', { name: peer, exact: true })

export const outgoingStatus = (page: Page, peer: string): Locator =>
  outgoingCall(page, peer).getByRole('status')

/** Панель управления звонком. */
export const callControls = (page: Page): Locator =>
  page.getByRole('group', { name: 'Управление звонком' })

/** Позвонить из открытого личного чата и дождаться «Вызов…». */
export async function startDirectCall(page: Page, peer: string): Promise<void> {
  const button = callButton(page, 'Позвонить')
  await expect(button).toBeEnabled({ timeout: 20_000 })
  await button.click()
  await expect(outgoingStatus(page, peer)).toHaveText('Вызов…')
}

/** Принять входящий вызов и дождаться экрана звонка. */
export async function acceptCall(page: Page, from: string): Promise<void> {
  const card = incomingCall(page, from)
  await expect(card).toBeVisible({ timeout: 15_000 })
  await card.getByRole('button', { name: /^Принять/ }).click()
  await expect(callControls(page)).toBeVisible()
}

/** Начать или войти в звонок группы из открытого чата группы. */
export async function joinGroupCall(page: Page): Promise<void> {
  const button = callButton(page, /^(Начать звонок|Войти в звонок)$/)
  await expect(button).toBeEnabled({ timeout: 20_000 })
  await button.click()
  await expect(callControls(page)).toBeVisible()
}

/** Кнопка микрофона на панели звонка. */
export const micButton = (page: Page): Locator =>
  callControls(page).getByRole('button', { name: /^Микрофон/ })
