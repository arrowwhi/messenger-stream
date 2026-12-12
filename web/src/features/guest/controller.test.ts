import { describe, expect, it } from 'vitest'
import { createGuestCallController, guestCallSnapshot } from './controller'
import { PREVIEW, SESSION } from './model/testing'
import type { GuestCallInput } from './model/guestFlow'

const INPUT: GuestCallInput = {
  linkToken: 'demo',
  session: {
    guestToken: SESSION.guest_token,
    callId: SESSION.call_id,
    peer: SESSION.peer,
    chatTitle: PREVIEW.chat_title,
    participants: PREVIEW.participants,
  },
}

describe('контроллер звонка гостя', () => {
  it('снимок гостя: свой peer, без показа экрана и гостевой ссылки, участники из превью', () => {
    const s = guestCallSnapshot(INPUT)
    expect(s.phase).toBe('idle')
    expect(s.kind).toBe('group')
    expect(s.title).toBe(PREVIEW.chat_title)
    expect(s.callId).toBe(SESSION.call_id)
    expect(s.self).toEqual({ peerId: SESSION.peer.peer_id, isGuest: true, canShareScreen: false })
    expect(s.guestLink).toBeNull()
    const self = s.participants.find((p) => p.isSelf)
    expect(self).toMatchObject({ name: 'Катя', isGuest: true, userId: null })
    expect(s.participants).toHaveLength(PREVIEW.participants.length + 1)
  })

  it('себя из превью не дублирует', () => {
    const s = guestCallSnapshot({
      ...INPUT,
      session: {
        ...INPUT.session,
        participants: [
          ...PREVIEW.participants,
          { peer_id: SESSION.peer.peer_id, user_id: null, name: 'Катя', is_guest: true },
        ],
      },
    })
    expect(s.participants.filter((p) => p.peerId === SESSION.peer.peer_id)).toHaveLength(1)
  })

  // Динамический импорт подставного модуля под нагрузкой бывает дольше 5 с
  it(
    'до адаптера Ф11 — подставной контроллер; join ведёт в проверку микрофона',
    { timeout: 30_000 },
    async () => {
      const controller = await createGuestCallController(INPUT)
      controller.actions.join({ guest: true })
      expect(controller.getSnapshot().phase).toBe('preparing')
      controller.dispose?.()
    },
  )
})
