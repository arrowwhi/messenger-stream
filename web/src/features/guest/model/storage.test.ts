import { describe, expect, it } from 'vitest'
import { createGuestSessionStorage } from './storage'
import type { StoredGuestSession } from './types'
import { guestNameMessage, normalizeGuestName, validateGuestName } from './validation'

const SESSION: StoredGuestSession = {
  guestToken: 'secret',
  callId: 'call-1',
  peer: {
    peer_id: 'peer-katya',
    user_id: null,
    is_guest: true,
    name: 'Катя',
    muted: false,
    mic_available: true,
    reconnecting: false,
    joined_at: '2026-12-11T15:05:00Z',
  },
  chatTitle: 'Поход',
  participants: [],
}

function memoryStorage() {
  const map = new Map<string, string>()
  return {
    map,
    getItem: (k: string) => map.get(k) ?? null,
    setItem: (k: string, v: string) => void map.set(k, v),
    removeItem: (k: string) => void map.delete(k),
  }
}

describe('createGuestSessionStorage', () => {
  it('сохраняет, читает и удаляет по токену ссылки', () => {
    const backing = memoryStorage()
    const storage = createGuestSessionStorage(backing)
    expect(storage.load('demo')).toBeNull()
    storage.save('demo', SESSION)
    expect([...backing.map.keys()]).toEqual(['stream.guest.demo'])
    expect(storage.load('demo')).toEqual(SESSION)
    expect(storage.load('other')).toBeNull()
    storage.clear('demo')
    expect(storage.load('demo')).toBeNull()
    expect(backing.map.size).toBe(0)
  })

  it('битая запись — как будто её нет, и она удаляется', () => {
    const backing = memoryStorage()
    backing.map.set('stream.guest.demo', '{"guestToken":1}')
    const storage = createGuestSessionStorage(backing)
    expect(storage.load('demo')).toBeNull()
    expect(backing.map.size).toBe(0)
    backing.map.set('stream.guest.demo', 'не json')
    expect(storage.load('demo')).toBeNull()
  })

  it('без sessionStorage — в памяти модуля', () => {
    const storage = createGuestSessionStorage(null)
    storage.save('demo', SESSION)
    expect(storage.load('demo')).toEqual(SESSION)
    storage.clear('demo')
    expect(storage.load('demo')).toBeNull()
  })
})

describe('имя гостя', () => {
  it('обрезка и границы 1–32 символа Unicode', () => {
    expect(normalizeGuestName('  Катя ')).toBe('Катя')
    expect(validateGuestName('')).toBe('required')
    expect(validateGuestName('К')).toBeNull()
    expect(validateGuestName('к'.repeat(32))).toBeNull()
    expect(validateGuestName('к'.repeat(33))).toBe('too_long')
    expect(validateGuestName('👋'.repeat(32))).toBeNull()
  })

  it('тексты ошибок по-русски, незнакомый код — общий текст', () => {
    expect(guestNameMessage('required')).toBe('Введите имя')
    expect(guestNameMessage('too_long')).toBe('Не длиннее 32 символов')
    expect(guestNameMessage('invalid')).toBe('Недопустимое имя')
  })
})
