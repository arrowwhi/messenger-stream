import { describe, expect, it } from 'vitest'
import { shouldPlayMessageSound, type MessageSoundInput } from './shouldPlayMessageSound'

/** Чужое текстовое сообщение в чат 7, открыт чат 3, вкладка видима и в фокусе. */
const base: MessageSoundInput = {
  authorId: 2,
  meId: 1,
  kind: 'text',
  chatId: 7,
  openChatId: 3,
  soundEnabled: true,
  pageHidden: false,
  windowFocused: true,
}

describe('shouldPlayMessageSound', () => {
  it('своё сообщение — тишина', () => {
    expect(shouldPlayMessageSound({ ...base, authorId: 1 })).toBe(false)
  })

  it('системное сообщение — тишина', () => {
    expect(shouldPlayMessageSound({ ...base, kind: 'system' })).toBe(false)
  })

  it('не знаем, кто я (meId null) — тишина', () => {
    expect(shouldPlayMessageSound({ ...base, meId: null })).toBe(false)
  })

  it('«Звук» выключен — тишина', () => {
    expect(shouldPlayMessageSound({ ...base, soundEnabled: false, pageHidden: true })).toBe(false)
  })

  it('вкладка скрыта — звук, даже если чат открыт', () => {
    expect(shouldPlayMessageSound({ ...base, openChatId: 7, pageHidden: true })).toBe(true)
  })

  it('вкладка в фокусе, тот же чат — тишина', () => {
    expect(shouldPlayMessageSound({ ...base, openChatId: 7 })).toBe(false)
  })

  it('вкладка в фокусе, другой чат — звук', () => {
    expect(shouldPlayMessageSound(base)).toBe(true)
  })

  it('вкладка в фокусе, список чатов (чат не открыт) — звук', () => {
    expect(shouldPlayMessageSound({ ...base, openChatId: null })).toBe(true)
  })

  it('окно без фокуса, тот же чат — звук', () => {
    expect(shouldPlayMessageSound({ ...base, openChatId: 7, windowFocused: false })).toBe(true)
  })
})
