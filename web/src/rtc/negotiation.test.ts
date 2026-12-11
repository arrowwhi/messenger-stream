import { describe, expect, it } from 'vitest'
import {
  CandidateQueue,
  ReplacementBook,
  compareBytes,
  isPolite,
  parseIceUfrag,
  parseSdpMedia,
  parseSdpOrigin,
  pickTransceiver,
  recreateAfterMs,
  recreateBackoffMs,
  remoteDescriptionAction,
  shouldIgnoreOffer,
} from './negotiation'

const sdp = (session: string, ufrag = 'abcd') =>
  [
    'v=0',
    `o=- ${session} 2 IN IP4 127.0.0.1`,
    's=-',
    'm=audio 9 UDP/TLS/RTP/SAVPF 111',
    `a=ice-ufrag:${ufrag}`,
  ].join('\r\n')

describe('роли', () => {
  it('вежливый — с большим peer_id, сравнение по байтам', () => {
    expect(isPolite('B', 'A')).toBe(true)
    expect(isPolite('A', 'B')).toBe(false)
    // По байтам заглавные меньше строчных: 'Z' (0x5a) < 'a' (0x61).
    expect(compareBytes('Z', 'a')).toBeLessThan(0)
    expect(isPolite('a', 'Z')).toBe(true)
    // Префикс меньше более длинной строки.
    expect(compareBytes('abc', 'abcd')).toBeLessThan(0)
    // '-' (0x2d) < '0' (0x30) < '_' (0x5f)
    expect(isPolite('_x', '-x')).toBe(true)
  })

  it('в паре ровно один вежливый', () => {
    const a = 'QW5uYVNtaXJub3ZhMDE'
    const b = 'S2F0eWFHdWVzdDAwMDE'
    expect(isPolite(a, b)).not.toBe(isPolite(b, a))
  })

  it('встречные offer: невежливый игнорирует, вежливый принимает', () => {
    const base = {
      type: 'offer' as const,
      makingOffer: true,
      signalingState: 'have-local-offer' as const,
    }
    expect(shouldIgnoreOffer({ ...base, polite: false })).toBe(true)
    expect(shouldIgnoreOffer({ ...base, polite: true })).toBe(false)
  })

  it('без встречного offer ничего не игнорируется', () => {
    expect(
      shouldIgnoreOffer({
        polite: false,
        type: 'offer',
        makingOffer: false,
        signalingState: 'stable',
      }),
    ).toBe(false)
    expect(
      shouldIgnoreOffer({
        polite: false,
        type: 'answer',
        makingOffer: true,
        signalingState: 'have-local-offer',
      }),
    ).toBe(false)
  })
})

describe('SDP', () => {
  it('разбирает o= и ice-ufrag', () => {
    expect(parseSdpOrigin(sdp('4611731400430051336'))).toEqual({
      sessionId: '4611731400430051336',
      version: '2',
    })
    expect(parseIceUfrag(sdp('1', 'XyZ1'))).toBe('XyZ1')
    expect(parseSdpOrigin('v=0')).toBeNull()
    expect(parseIceUfrag('v=0')).toBeNull()
  })

  it('новое соединение собеседника распознаётся по o=', () => {
    expect(remoteDescriptionAction(null, 'offer', '1')).toBe('apply')
    expect(remoteDescriptionAction('1', 'offer', '1')).toBe('apply')
    expect(remoteDescriptionAction('1', 'offer', '2')).toBe('recreate-and-answer')
    expect(remoteDescriptionAction('1', 'answer', '2')).toBe('recreate-and-offer')
  })
})

describe('очередь кандидатов', () => {
  it('копит до удалённого описания и отдаёт подходящие', () => {
    const q = new CandidateQueue()
    expect(q.push({ candidate: 'c1', usernameFragment: 'new' })).toBeNull()
    expect(q.push({ candidate: 'c2', usernameFragment: 'old' })).toBeNull()
    expect(q.push({ candidate: 'c3' })).toBeNull()
    expect(q.size).toBe(3)
    const out = q.setRemote('new')
    expect(out.map((c) => c?.candidate)).toEqual(['c1', 'c3'])
    expect(q.dropped).toBe(1)
  })

  it('после описания: текущее поколение — сразу, прежнее — отбрасывается', () => {
    const q = new CandidateQueue()
    q.setRemote('g2')
    expect(q.push({ candidate: 'a', usernameFragment: 'g2' })).toEqual({
      apply: true,
      candidate: { candidate: 'a', usernameFragment: 'g2' },
    })
    expect(q.push({ candidate: 'b', usernameFragment: 'g1' })).toBeNull()
    expect(q.dropped).toBe(1)
    expect(q.push(null)).toEqual({ apply: true, candidate: null })
  })

  it('перезапуск ICE: смена ufrag отсекает старые кандидаты', () => {
    const q = new CandidateQueue()
    q.setRemote('g1')
    q.setRemote('g2')
    expect(q.push({ candidate: 'x', usernameFragment: 'g1' })).toBeNull()
  })

  it('reset (новое соединение) выбрасывает накопленное', () => {
    const q = new CandidateQueue()
    q.push({ candidate: 'x' })
    q.reset()
    expect(q.size).toBe(0)
    expect(q.dropped).toBe(1)
    expect(q.push({ candidate: 'y' })).toBeNull() // снова ждём описания
  })
})

describe('восстановление', () => {
  it('невежливый пересоздаёт раньше вежливого', () => {
    expect(recreateAfterMs(false)).toBeLessThan(recreateAfterMs(true))
  })

  it('нарастающая пауза и предел попыток', () => {
    expect([1, 2, 3, 4, 5].map(recreateBackoffMs)).toEqual([0, 2000, 4000, 8000, 16000])
    expect(recreateBackoffMs(6)).toBeNull()
    expect(recreateBackoffMs(0)).toBeNull()
  })
})

describe('переназначение после replaced', () => {
  const now = 1_000

  it('тот же пользователь, та же сессия SDP — переназначить', () => {
    const b = new ReplacementBook()
    b.add({
      oldPeerId: 'old',
      userId: 7,
      isGuest: false,
      remoteSessionId: 'S1',
      deadline: now + 5000,
    })
    expect(b.findByUser(7)?.oldPeerId).toBe('old')
    expect(b.matchOffer({ userId: 7, isGuest: false, sessionId: 'S1' }, now)).toEqual({
      matched: 'old',
      rejected: [],
    })
    expect(b.size).toBe(0)
  })

  it('тот же пользователь, другая сессия (другое устройство) — старое закрыть', () => {
    const b = new ReplacementBook()
    b.add({
      oldPeerId: 'old',
      userId: 7,
      isGuest: false,
      remoteSessionId: 'S1',
      deadline: now + 5000,
    })
    expect(b.matchOffer({ userId: 7, isGuest: false, sessionId: 'S2' }, now)).toEqual({
      matched: null,
      rejected: ['old'],
    })
    expect(b.size).toBe(0)
  })

  it('другой пользователь с той же сессией не совпадает', () => {
    const b = new ReplacementBook()
    b.add({
      oldPeerId: 'old',
      userId: 7,
      isGuest: false,
      remoteSessionId: 'S1',
      deadline: now + 5000,
    })
    expect(b.matchOffer({ userId: 8, isGuest: false, sessionId: 'S1' }, now)).toEqual({
      matched: null,
      rejected: [],
    })
    expect(b.size).toBe(1)
  })

  it('гость (user_id null) — только по сессии SDP, несовпадение не снимает запись', () => {
    const b = new ReplacementBook()
    b.add({
      oldPeerId: 'g-old',
      userId: null,
      isGuest: true,
      remoteSessionId: 'G1',
      deadline: now + 5000,
    })
    expect(b.mayMatch({ userId: null, isGuest: true })).toBe(true)
    expect(b.mayMatch({ userId: 3, isGuest: false })).toBe(false)
    // Другой гость — не совпал, но и чужую запись не трогаем (ждём таймаута).
    expect(b.matchOffer({ userId: null, isGuest: true, sessionId: 'G9' }, now)).toEqual({
      matched: null,
      rejected: [],
    })
    expect(b.matchOffer({ userId: null, isGuest: true, sessionId: 'G1' }, now).matched).toBe(
      'g-old',
    )
    // Пользователь не может забрать соединение гостя.
    b.add({
      oldPeerId: 'g2',
      userId: null,
      isGuest: true,
      remoteSessionId: 'G2',
      deadline: now + 5000,
    })
    expect(b.matchOffer({ userId: 1, isGuest: false, sessionId: 'G2' }, now).matched).toBeNull()
  })

  it('по таймауту запись снимается и больше не совпадает', () => {
    const b = new ReplacementBook()
    b.add({
      oldPeerId: 'old',
      userId: 7,
      isGuest: false,
      remoteSessionId: 'S1',
      deadline: now + 5000,
    })
    expect(b.takeExpired(now + 4999)).toEqual([])
    expect(
      b.matchOffer({ userId: 7, isGuest: false, sessionId: 'S1' }, now + 5000).matched,
    ).toBeNull()
    expect(b.takeExpired(now + 5000).map((x) => x.oldPeerId)).toEqual(['old'])
    expect(b.size).toBe(0)
  })

  it('без описания (сессия неизвестна) переназначения нет', () => {
    const b = new ReplacementBook()
    b.add({
      oldPeerId: 'old',
      userId: 7,
      isGuest: false,
      remoteSessionId: null,
      deadline: now + 5000,
    })
    expect(b.matchOffer({ userId: 7, isGuest: false, sessionId: 'S1' }, now)).toEqual({
      matched: null,
      rejected: ['old'],
    })
  })
})

describe('выбор transceiver по m-строкам', () => {
  const offer = [
    'v=0',
    'o=- 1 2 IN IP4 127.0.0.1',
    's=-',
    'm=audio 9 UDP/TLS/RTP/SAVPF 111',
    'a=mid:0',
    'm=video 9 UDP/TLS/RTP/SAVPF 96',
    'a=mid:1',
    '',
  ].join('\r\n')
  const tr = (mid: string | null, kind: string, stopped = false) => ({ mid, kind, stopped })

  it('разбирает m-строки и mid по порядку', () => {
    expect(parseSdpMedia(offer)).toEqual([
      { kind: 'audio', mid: '0' },
      { kind: 'video', mid: '1' },
    ])
    expect(parseSdpMedia('v=0\nm=audio 9 X 0\n')).toEqual([{ kind: 'audio', mid: null }])
  })

  it('встречное пересоздание: свои несогласованные transceiver впереди — берём согласованные', () => {
    // После отката у вежливой стороны остались свои (без mid) и появились созданные чужим offer.
    const list = [tr(null, 'audio'), tr(null, 'video'), tr('0', 'audio'), tr('1', 'video')]
    expect(pickTransceiver(list, offer, 'audio')).toBe(list[2])
    expect(pickTransceiver(list, offer, 'video')).toBe(list[3])
  })

  it('свои места с чужими mid после пересогласования', () => {
    const list = [tr('5', 'audio'), tr('0', 'audio'), tr('1', 'video')]
    expect(pickTransceiver(list, offer, 'audio')).toBe(list[1])
  })

  it('остановленные пропускаем; без описания — первый живой этого вида', () => {
    const list = [tr('0', 'audio', true), tr(null, 'audio'), tr(null, 'video')]
    expect(pickTransceiver(list, offer, 'audio')).toBe(list[1])
    expect(pickTransceiver(list, null, 'video')).toBe(list[2])
    expect(pickTransceiver([tr(null, 'video')], null, 'audio')).toBeNull()
  })
})
