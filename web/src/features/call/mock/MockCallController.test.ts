// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { CallEvent } from '../model/types'
import { MockCallController } from './MockCallController'
import { SCENARIOS } from './scenarios'

function scenario(id: string) {
  const found = SCENARIOS.find((s) => s.id === id)
  if (!found) throw new Error(`Нет сценария ${id}`)
  return found
}

function controllerFor(id: string) {
  const s = scenario(id)
  return new MockCallController(s.create(), { ...s.options, animateSpeaking: false, latency: 100 })
}

describe('MockCallController', () => {
  let controller: MockCallController

  beforeEach(() => vi.useFakeTimers())
  afterEach(() => {
    controller.dispose()
    vi.useRealTimers()
  })

  it('без изменений getSnapshot возвращает ту же ссылку', () => {
    controller = controllerFor('call-3')
    const first = controller.getSnapshot()
    expect(controller.getSnapshot()).toBe(first)
    vi.advanceTimersByTime(10_000)
    expect(controller.getSnapshot()).toBe(first)
  })

  it('toggleMic меняет снимок и уведомляет подписчиков', () => {
    controller = controllerFor('call-3')
    const listener = vi.fn()
    controller.subscribe(listener)
    const before = controller.getSnapshot()
    expect(before.mic.status).toBe('on')

    controller.actions.toggleMic()

    const after = controller.getSnapshot()
    expect(after).not.toBe(before)
    expect(after.mic.status).toBe('muted')
    expect(after.participants.find((p) => p.isSelf)?.muted).toBe(true)
    expect(listener).toHaveBeenCalled()
  })

  it('отписка прекращает уведомления', () => {
    controller = controllerFor('call-3')
    const listener = vi.fn()
    const unsubscribe = controller.subscribe(listener)
    unsubscribe()
    controller.actions.toggleMic()
    expect(listener).not.toHaveBeenCalled()
  })

  it('сообщение в чат: «отправляется», затем «отправлено»', () => {
    controller = controllerFor('guest-chat-empty')
    controller.actions.sendChatMessage('  Всем привет  ')
    const sent = controller.getSnapshot().chat.messages.at(-1)
    expect(sent?.text).toBe('Всем привет')
    expect(sent?.status).toBe('sending')
    vi.advanceTimersByTime(100)
    expect(controller.getSnapshot().chat.messages.at(-1)?.status).toBe('sent')
  })

  it('гостевая ссылка: создание и отзыв с событием', () => {
    controller = controllerFor('link-none')
    const events: CallEvent[] = []
    controller.onEvent((e) => events.push(e))

    controller.actions.createGuestLink()
    expect(controller.getSnapshot().guestLinkBusy).toBe(true)
    vi.advanceTimersByTime(100)
    expect(controller.getSnapshot().guestLink?.url).toMatch(/\/g\//)

    controller.actions.revokeGuestLink()
    vi.advanceTimersByTime(100)
    expect(controller.getSnapshot().guestLink).toBeNull()
    expect(events).toContainEqual({ type: 'guest_link_revoked' })
  })

  it('показ экрана занят другим — событие screen_busy, снимок не меняется', () => {
    controller = controllerFor('screen-busy')
    const events: CallEvent[] = []
    controller.onEvent((e) => events.push(e))
    const before = controller.getSnapshot()
    controller.actions.startScreenShare()
    expect(controller.getSnapshot()).toBe(before)
    expect(events[0]?.type).toBe('screen_busy')
  })

  it('выход завершает звонок', () => {
    controller = controllerFor('call-3')
    controller.actions.leave()
    expect(controller.getSnapshot().phase).toBe('ended')
    expect(controller.getSnapshot().endReason).toBe('left')
  })

  it('вход без микрофона: микрофон выключен, звонок активен', () => {
    controller = controllerFor('prepare-denied')
    controller.actions.join({ chatId: 20 }, { withoutMic: true })
    expect(controller.getSnapshot().mic.status).toBe('off')
    vi.advanceTimersByTime(100)
    expect(controller.getSnapshot().phase).toBe('active')
  })
})
