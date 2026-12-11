import { describe, expect, it } from 'vitest'
import { countUnread, isChatAvailable, participantKey } from './selectors'
import type { CallChatMessageView, CallParticipantView } from './types'

function person(patch: Partial<CallParticipantView>): CallParticipantView {
  return {
    peerId: 'peer-1',
    userId: 1,
    name: 'Анна Смирнова',
    isSelf: false,
    isGuest: false,
    muted: false,
    micAvailable: true,
    speaking: false,
    sharingScreen: false,
    connection: 'connected',
    ...patch,
  }
}

function text(id: string, isSelf = false): CallChatMessageView {
  return {
    id,
    kind: 'text',
    event: null,
    peerId: isSelf ? 'peer-self' : 'peer-1',
    name: isSelf ? 'Я' : 'Катя',
    isGuest: !isSelf,
    isSelf,
    text: 'Привет',
    sentAt: '2026-01-01T10:00:00.000Z',
    status: 'sent',
  }
}

describe('isChatAvailable — чат звонка только при госте', () => {
  const members = [person({ isSelf: true }), person({ peerId: 'peer-2', userId: 2 })]
  const guest = person({ peerId: 'peer-g', userId: null, name: 'Катя', isGuest: true })

  it('групповой звонок без гостя — чата нет', () => {
    expect(isChatAvailable({ kind: 'group', participants: members })).toBe(false)
  })

  it('групповой звонок с гостем — чат есть', () => {
    expect(isChatAvailable({ kind: 'group', participants: [...members, guest] })).toBe(true)
  })

  it('личный звонок — чата нет', () => {
    expect(isChatAvailable({ kind: 'direct', participants: [...members, guest] })).toBe(false)
  })
})

describe('countUnread', () => {
  const messages = [text('a'), text('b', true), text('c'), text('d')]

  it('ничего не прочитано — все чужие сообщения', () => {
    expect(countUnread(messages, null)).toBe(3)
  })

  it('считает чужие после прочитанного', () => {
    expect(countUnread(messages, 'b')).toBe(2)
    expect(countUnread(messages, 'd')).toBe(0)
  })
})

describe('participantKey', () => {
  it('ключ по userId, у гостя — по peerId', () => {
    expect(participantKey({ userId: 7, peerId: 'p' })).toBe('u7')
    expect(participantKey({ userId: null, peerId: 'p' })).toBe('pp')
  })
})
