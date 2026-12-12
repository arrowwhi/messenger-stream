// Адаптер движка: снимок и его стабильность, вход/выход/повторный вход и обрыв на подставной
// комнате (настоящий движок), личный вызов и входящие на управляемом канале, чат звонка.

import { afterEach, describe, expect, it, vi } from 'vitest'
import { createCallEngine, type CallEngine } from '@/rtc'
import { connectToRoom } from '@/rtc/dev/memory'
import { MockRoom, type RoomConn, type RoomServerFrame } from '@/rtc/dev/room'
import type { CallState } from '@/api/generated/ws'
import type { CallEvent, CallPhase } from '../model/types'
import {
  createCallController,
  type CallControllerChannel,
  type CallControllerHandle,
} from './createCallController'
import { gateSignaling } from './signalingGate'
import {
  FakeChannel,
  callState,
  fakeDevices,
  fakePeerConnection,
  peer,
  ring,
  settle,
  until,
} from './testing'

const cleanup: (() => void)[] = []
afterEach(() => {
  for (const fn of cleanup.splice(0)) fn()
})

function engineOn(signaling: Parameters<typeof createCallEngine>[0]['signaling']): CallEngine {
  const engine = createCallEngine({
    signaling,
    mediaDevices: fakeDevices,
    getIceServers: () => Promise.resolve({ ice_servers: [], ttl: 3600 }),
    createPeerConnection: fakePeerConnection,
  })
  cleanup.push(() => engine.dispose())
  return engine
}

function track(controller: CallControllerHandle) {
  const phases: CallPhase[] = [controller.getSnapshot().phase]
  const events: CallEvent[] = []
  cleanup.push(
    controller.subscribe(() => {
      const p = controller.getSnapshot().phase
      if (phases.at(-1) !== p) phases.push(p)
    }),
    controller.onEvent((e) => events.push(e)),
  )
  return { phases, events }
}

// ——— группа на подставной комнате ———

let pid = 0
function groupSetup() {
  const room = new MockRoom({
    chatId: 10,
    title: 'Друзья',
    peerId: () => `peer${String(++pid).padStart(14, '0')}`,
  })
  const channel = connectToRoom(room, { key: 'u1', userId: 1, name: 'Анна', isGuest: false })
  channel.latencyMs = 1
  channel.connect()
  const engine = engineOn(channel)
  const controller = createCallController({
    engine,
    channel: channel as unknown as CallControllerChannel,
    guestLinks: null,
    resolveChat: (id) => (id === 10 ? { title: 'Друзья', kind: 'group' } : null),
  })
  cleanup.push(() => controller.dispose())
  return { room, channel, engine, controller, ...track(controller) }
}

/** Участник без движка, чтобы комната не закрывалась. */
function rawMember(room: MockRoom, userId: number) {
  const frames: RoomServerFrame[] = []
  const conn: RoomConn = {
    id: `raw${userId}`,
    identity: { key: `u${userId}`, userId, name: `U${userId}`, isGuest: false },
    deliver: (f) => frames.push(f),
  }
  room.handle(conn, { type: 'call.join', id: 'j', payload: { chat_id: room.chatId } })
  return { conn, frames }
}

describe('снимок', () => {
  it('та же ссылка, пока ничего из показанного не менялось', async () => {
    const { controller, engine } = groupSetup()
    const first = controller.getSnapshot()
    expect(controller.getSnapshot()).toBe(first)
    // Поле движка, которого нет в снимке: ссылка не меняется, подписчики не зовутся.
    let calls = 0
    cleanup.push(controller.subscribe(() => calls++))
    engine.store.setState({ error: { code: 'x', message: 'y' } })
    expect(controller.getSnapshot()).toBe(first)
    expect(calls).toBe(0)

    controller.actions.join({ chatId: 10 })
    await until(() => controller.getSnapshot().phase === 'active')
    const active = controller.getSnapshot()
    const participants = active.participants
    // Смена флага, которого нет в снимке, — части снимка остаются теми же ссылками.
    engine.store.setState({ error: null })
    expect(controller.getSnapshot()).toBe(active)
    expect(controller.getSnapshot().participants).toBe(participants)
  })

  it('сопоставление: название из чата, вид, участники, микрофон', async () => {
    const { controller } = groupSetup()
    controller.actions.join({ chatId: 10 })
    await until(() => controller.getSnapshot().phase === 'active')
    const s = controller.getSnapshot()
    expect(s.title).toBe('Друзья')
    expect(s.kind).toBe('group')
    expect(s.chatId).toBe(10)
    expect(s.callId).not.toBeNull()
    expect(s.participants).toHaveLength(1)
    expect(s.participants[0]).toMatchObject({ isSelf: true, name: 'Анна', connection: 'connected' })
    expect(s.mic.status).toBe('on')
    controller.actions.toggleMic()
    expect(controller.getSnapshot().mic.status).toBe('muted')
  })
})

describe('групповой звонок', () => {
  it('вход: preparing → joining → active; выход: ended/left', async () => {
    const { controller, phases } = groupSetup()
    controller.actions.join({ chatId: 10 })
    await until(() => controller.getSnapshot().phase === 'active')
    expect(phases).toEqual(['idle', 'preparing', 'joining', 'active'])
    controller.actions.leave()
    expect(controller.getSnapshot().phase).toBe('ended')
    expect(controller.getSnapshot().endReason).toBe('left')
    expect(phases.at(-1)).toBe('ended')
  })

  it('повторный вход в тот же звонок после выхода', async () => {
    const { controller, room, phases } = groupSetup()
    rawMember(room, 2)
    controller.actions.join({ chatId: 10 })
    await until(() => controller.getSnapshot().phase === 'active')
    const callId = controller.getSnapshot().callId
    controller.actions.leave()
    await settle()
    controller.actions.join({ chatId: 10 })
    await until(() => controller.getSnapshot().phase === 'active')
    expect(controller.getSnapshot().callId).toBe(callId)
    expect(controller.getSnapshot().participants).toHaveLength(2)
    expect(phases).toEqual([
      'idle',
      'preparing',
      'joining',
      'active',
      'ended',
      'preparing',
      'joining',
      'active',
    ])
  })

  it('обрыв канала и ready {recovered}: reconnecting → active в том же звонке', async () => {
    const { controller, channel, room } = groupSetup()
    rawMember(room, 2)
    controller.actions.join({ chatId: 10 })
    await until(() => controller.getSnapshot().phase === 'active')
    const callId = controller.getSnapshot().callId
    channel.drop()
    expect(controller.getSnapshot().phase).toBe('reconnecting')
    channel.connect() // ready {recovered: true}, ready.calls — полный список комнаты
    await until(() => controller.getSnapshot().phase === 'active')
    expect(controller.getSnapshot().callId).toBe(callId)
  })

  it('обрыв, пока звонок закончился: ended', async () => {
    const { controller, channel, room } = groupSetup()
    const other = rawMember(room, 2)
    controller.actions.join({ chatId: 10 })
    await until(() => controller.getSnapshot().phase === 'active')
    channel.drop()
    // Пока нас нет, место держится; второй выходит, затем удержание истекает.
    room.handle(other.conn, {
      type: 'call.leave',
      payload: { call_id: controller.getSnapshot().callId! },
    })
    room.kick([...room.places.keys()][0]!)
    channel.connect()
    await until(() => controller.getSnapshot().phase === 'ended')
    expect(controller.getSnapshot().endReason).toBe('ended')
  })

  it('чат звонка: sending → эхо сервера (своё), чужое — не своё', async () => {
    const { controller, room } = groupSetup()
    const other = rawMember(room, 2)
    controller.actions.join({ chatId: 10 })
    await until(() => controller.getSnapshot().phase === 'active')
    controller.actions.sendChatMessage('  привет  ')
    const pending = controller.getSnapshot().chat.messages
    expect(pending).toHaveLength(1)
    expect(pending[0]).toMatchObject({ text: 'привет', status: 'sending', isSelf: true })
    await until(() => controller.getSnapshot().chat.messages[0]?.status === 'sent')
    await until(() => /^\d+$/.test(controller.getSnapshot().chat.messages[0]!.id))
    expect(controller.getSnapshot().chat.messages).toHaveLength(1)
    expect(controller.getSnapshot().chat.messages[0]).toMatchObject({ isSelf: true })

    room.handle(other.conn, {
      type: 'call.chat.send',
      id: 'x',
      payload: { call_id: controller.getSnapshot().callId!, client_id: 'k1', text: 'и тебе' },
    })
    await until(() => controller.getSnapshot().chat.messages.length === 2)
    expect(controller.getSnapshot().chat.messages[1]).toMatchObject({
      text: 'и тебе',
      isSelf: false,
      name: 'U2',
    })
  })
})

// ——— личный вызов и входящие на управляемом канале ———

type InitialRinging = Parameters<typeof createCallController>[0]['initialRinging']

/** `ready: false` — первый ready прошёл до создания адаптера (как при ленивой загрузке). */
function directSetup(
  opts: { initialRinging?: InitialRinging; ready?: boolean; gate?: boolean } = {},
) {
  const channel = new FakeChannel()
  const gate = opts.gate ? gateSignaling(channel.asSignaling()) : null
  const engine = engineOn(gate ? gate.signaling : channel.asSignaling())
  const controller = createCallController({
    engine,
    channel: channel.asAdapterChannel(),
    guestLinks: null,
    resolveChat: (id) => (id === 7 ? { title: 'Олег Ким', kind: 'direct' } : null),
    initialRinging: opts.initialRinging,
    signalingGate: gate ?? undefined,
  })
  cleanup.push(() => controller.dispose())
  if (opts.ready !== false) channel.ready()
  return { channel, engine, controller, ...track(controller) }
}

describe('личный исходящий вызов', () => {
  it('ringing до принятия, затем active', async () => {
    const { channel, controller, phases } = directSetup()
    controller.actions.invite(7)
    expect(controller.getSnapshot()).toMatchObject({
      phase: 'ringing',
      kind: 'direct',
      title: 'Олег Ким',
      chatId: 7,
    })
    expect(channel.last('call.invite')?.payload).toEqual({ chat_id: 7 })
    // Порядок сервера (PROTOCOL.md §1, §4): call.state {ringing}, затем ack {call_id}.
    channel.emit('call.state', callState()) // звонящий в комнате, state: ringing
    channel.ack('call.invite', 'c1')
    await settle()
    expect(controller.getSnapshot().phase).toBe('ringing')
    expect(controller.getSnapshot().callId).toBe('c1')
    channel.emit('call.peer.joined', { call_id: 'c1', peer: peer('pB', 2, 'Олег Ким') })
    channel.emit(
      'call.state',
      callState({ state: 'active', peers: [peer('pA', 1, 'Анна'), peer('pB', 2, 'Олег Ким')] }),
    )
    await until(() => controller.getSnapshot().phase === 'active')
    expect(controller.getSnapshot().participants).toHaveLength(2)
    expect(phases).toEqual(['idle', 'ringing', 'active'])
  })

  for (const reason of ['declined', 'no_answer', 'busy', 'cancelled'] as const) {
    it(`итог вызова: ${reason}`, async () => {
      const { channel, controller } = directSetup()
      controller.actions.invite(7)
      channel.ack('call.invite', 'c1')
      channel.emit('call.state', callState())
      await settle()
      channel.emit('call.ended', { call_id: 'c1', chat_id: 7, reason })
      expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: reason })
    })
  }

  it('busy: call.ended раньше ack (движок звонка не видел), ack вызов не воскрешает', async () => {
    const { channel, engine, controller, phases } = directSetup()
    controller.actions.invite(7)
    // Порядок сервера (PROTOCOL.md §4): call.ended {busy}, затем ack {call_id}, call.state нет.
    channel.emit('call.ended', { call_id: 'c1', chat_id: 7, reason: 'busy' })
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'busy' })
    channel.ack('call.invite', 'c1')
    await settle()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'busy' })
    expect(phases).toEqual(['idle', 'ringing', 'ended'])
    expect(engine.store.getState().phase).toBe('idle')
    expect(channel.last('call.cancel')).toBeUndefined()
    // Следующий вызов — с чистого листа.
    controller.actions.invite(7)
    expect(controller.getSnapshot().phase).toBe('ringing')
  })

  it('до ack: конец входящего из того же чата — не итог своего вызова', async () => {
    const { channel, controller } = directSetup()
    channel.emit('call.ring', ring('r1', 7))
    controller.actions.invite(7)
    channel.emit('call.ended', { call_id: 'r1', chat_id: 7, reason: 'cancelled' })
    expect(controller.incoming!.getSnapshot()).toBeNull()
    expect(controller.getSnapshot().phase).toBe('ringing')
    channel.emit('call.ended', { call_id: 'c1', chat_id: 7, reason: 'busy' })
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'busy' })
  })

  it('до ack: конец звонка в другом чате — не итог своего вызова', async () => {
    const { channel, controller } = directSetup()
    controller.actions.invite(7)
    channel.emit('call.ended', { call_id: 'c0', chat_id: 8, reason: 'hangup' })
    expect(controller.getSnapshot().phase).toBe('ringing')
  })

  it('отмена до ack, затем call.ended {busy} и ack: отменять на сервере нечего', async () => {
    const { channel, controller } = directSetup()
    controller.actions.invite(7)
    controller.actions.cancelInvite()
    channel.emit('call.ended', { call_id: 'c9', chat_id: 7, reason: 'busy' })
    channel.ack('call.invite', 'c9')
    await settle()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'cancelled' })
    expect(channel.last('call.cancel')).toBeUndefined()
  })

  it('отменил до ack и позвонил снова: busy отменённого не задевает новый вызов', async () => {
    const { channel, controller } = directSetup()
    controller.actions.invite(7)
    controller.actions.cancelInvite()
    controller.actions.invite(7)
    // Ответы — по порядку команд: сначала по отменённому, потом по новому.
    channel.emit('call.ended', { call_id: 'c9', chat_id: 7, reason: 'busy' })
    channel.requests.filter((r) => r.type === 'call.invite')[0]!.resolve({ id: 'a', call_id: 'c9' })
    await settle(1)
    expect(controller.getSnapshot().phase).toBe('ringing')
    expect(channel.last('call.cancel')).toBeUndefined()
    channel.emit('call.ended', { call_id: 'c10', chat_id: 7, reason: 'busy' })
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'busy' })
  })

  describe('обрыв, пока вызов звонит', () => {
    async function ringingThenDrop() {
      const ctx = directSetup()
      ctx.controller.actions.invite(7)
      ctx.channel.emit('call.state', callState())
      ctx.channel.ack('call.invite', 'c1')
      await until(() => ctx.engine.store.getState().callId === 'c1')
      ctx.channel.drop()
      // Неотвеченный вызов в ready.calls не попадает (PROTOCOL.md §2 п. 4, §4).
      ctx.channel.ready({ calls: [] }, true)
      await settle()
      return ctx
    }

    it('возврат call.join {chat_id}: ringing, затем принятие — active', async () => {
      const { channel, controller, phases } = await ringingThenDrop()
      expect(channel.last('call.join')?.payload).toEqual({ chat_id: 7 })
      expect(controller.getSnapshot()).toMatchObject({ phase: 'ringing', callId: 'c1' })
      channel.emit(
        'call.state',
        callState({ self_peer_id: 'pA2', peers: [peer('pA2', 1, 'Анна')] }),
      )
      channel.ack('call.join', 'c1')
      await settle()
      expect(controller.getSnapshot()).toMatchObject({ phase: 'ringing', callId: 'c1' })
      channel.emit('call.peer.joined', { call_id: 'c1', peer: peer('pB', 2, 'Олег Ким') })
      channel.emit(
        'call.state',
        callState({
          state: 'active',
          self_peer_id: 'pA2',
          peers: [peer('pA2', 1, 'Анна'), peer('pB', 2, 'Олег Ким')],
        }),
      )
      await until(() => controller.getSnapshot().phase === 'active')
      expect(phases).toEqual(['idle', 'ringing', 'active'])
    })

    it('вызов закончился без нас: call.join → not_found — ended', async () => {
      const { channel, controller } = await ringingThenDrop()
      channel.last('call.join')!.reject({ code: 'not_found', message: 'нет звонка' })
      await until(() => controller.getSnapshot().phase === 'ended')
      expect(controller.getSnapshot().endReason).toBe('ended')
    })

    it('вызов закончился, в чате уже звонит чужой: call.join → busy — ended', async () => {
      const { channel, controller } = await ringingThenDrop()
      channel.last('call.join')!.reject({ code: 'busy', message: 'занято' })
      await until(() => controller.getSnapshot().phase === 'ended')
      expect(controller.getSnapshot().endReason).toBe('ended')
    })

    it('итог пришёл в новом соединении: call.ended {no_answer}', async () => {
      const { channel, controller } = await ringingThenDrop()
      channel.emit('call.ended', { call_id: 'c1', chat_id: 7, reason: 'no_answer' })
      expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'no_answer' })
    })
  })

  it('разговор завершён (hangup) — «Звонок завершён»', async () => {
    const { channel, controller } = directSetup()
    controller.actions.invite(7)
    channel.ack('call.invite', 'c1')
    channel.emit(
      'call.state',
      callState({ state: 'active', peers: [peer('pA', 1, 'Анна'), peer('pB', 2, 'Олег Ким')] }),
    )
    await until(() => controller.getSnapshot().phase === 'active')
    channel.emit('call.ended', { call_id: 'c1', chat_id: 7, reason: 'hangup', duration_sec: 61 })
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'ended' })
  })

  it('отмена: call.cancel и ended/cancelled сразу', async () => {
    const { channel, controller } = directSetup()
    controller.actions.invite(7)
    channel.ack('call.invite', 'c1')
    channel.emit('call.state', callState())
    await settle()
    controller.actions.cancelInvite()
    expect(channel.last('call.cancel')?.payload).toEqual({ call_id: 'c1' })
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'cancelled' })
    channel.emit('call.ended', { call_id: 'c1', chat_id: 7, reason: 'cancelled' })
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'cancelled' })
  })

  it('отмена до ack: call.cancel уходит по ack', async () => {
    const { channel, controller } = directSetup()
    controller.actions.invite(7)
    controller.actions.cancelInvite()
    expect(channel.last('call.cancel')).toBeUndefined()
    channel.ack('call.invite', 'c9')
    await settle(1)
    expect(channel.last('call.cancel')?.payload).toEqual({ call_id: 'c9' })
  })

  it('отмена до ack, затем ack и call.state: движок не входит, микрофон не просим', async () => {
    const mic = vi.spyOn(fakeDevices, 'getUserMedia')
    cleanup.push(() => mic.mockRestore())
    const { channel, engine, controller, phases } = directSetup({ gate: true })
    controller.actions.invite(7)
    controller.actions.cancelInvite()
    channel.ack('call.invite', 'c9')
    await settle(1)
    channel.emit('call.state', callState({ call_id: 'c9' }))
    await settle()
    expect(engine.store.getState().phase).toBe('idle')
    expect(mic).not.toHaveBeenCalled()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'cancelled' })
    expect(phases).toEqual(['idle', 'ringing', 'ended'])
    expect(channel.requests.filter((r) => r.type === 'call.cancel')).toHaveLength(1)
  })

  it('отмена до ack, call.state раньше ack: отмена по call.state, без повтора по ack', async () => {
    const mic = vi.spyOn(fakeDevices, 'getUserMedia')
    cleanup.push(() => mic.mockRestore())
    const { channel, engine, controller } = directSetup({ gate: true })
    controller.actions.invite(7)
    controller.actions.cancelInvite()
    channel.emit('call.state', callState({ call_id: 'c9' }))
    expect(channel.last('call.cancel')?.payload).toEqual({ call_id: 'c9' })
    channel.ack('call.invite', 'c9')
    await settle()
    expect(engine.store.getState().phase).toBe('idle')
    expect(mic).not.toHaveBeenCalled()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'cancelled' })
    expect(channel.requests.filter((r) => r.type === 'call.cancel')).toHaveLength(1)
  })

  it('отмена до ack без фильтра канала: звонок не показывается, движок выходит', async () => {
    const { channel, controller, phases } = directSetup()
    controller.actions.invite(7)
    controller.actions.cancelInvite()
    channel.ack('call.invite', 'c9')
    await settle(1)
    channel.emit('call.state', callState({ call_id: 'c9' }))
    await settle()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'cancelled' })
    expect(phases).toEqual(['idle', 'ringing', 'ended'])
    expect(channel.last('call.leave')?.payload).toEqual({ call_id: 'c9' })
  })

  it('ошибка call.invite: тост и снова idle', async () => {
    const { channel, controller, events } = directSetup()
    controller.actions.invite(7)
    channel.last('call.invite')!.reject({ code: 'busy', message: 'busy' })
    await settle(1)
    expect(controller.getSnapshot().phase).toBe('idle')
    expect(events.at(-1)?.type).toBe('error')
  })

  it('прошлый итог не возвращается после неудачного вызова', async () => {
    const { channel, controller } = directSetup()
    controller.actions.invite(7)
    channel.ack('call.invite', 'c1')
    channel.emit('call.state', callState())
    await settle()
    channel.emit('call.ended', { call_id: 'c1', chat_id: 7, reason: 'declined' })
    controller.actions.invite(7)
    expect(controller.getSnapshot().phase).toBe('ringing')
    channel.last('call.invite')!.reject({ code: 'internal', message: 'Ошибка сервера' })
    await settle(1)
    expect(controller.getSnapshot()).toMatchObject({ phase: 'idle', endReason: null })
  })
})

describe('входящий вызов', () => {
  it('call.ring → карточка; answered_elsewhere — тихо исчезает', () => {
    const { channel, controller } = directSetup()
    const incoming = controller.incoming!
    expect(incoming.getSnapshot()).toBeNull()
    channel.emit('call.ring', ring('r1', 7))
    const view = incoming.getSnapshot()
    expect(view).toMatchObject({ callId: 'r1', chatId: 7, from: { userId: 2, name: 'Олег Ким' } })
    expect(incoming.getSnapshot()).toBe(view)
    channel.emit('call.ended', { call_id: 'r1', chat_id: 7, reason: 'answered_elsewhere' })
    expect(incoming.getSnapshot()).toBeNull()
    expect(controller.getSnapshot().phase).toBe('idle')
  })

  it('ready.ringing — полный список при каждом ready', () => {
    const { channel, controller } = directSetup()
    const incoming = controller.incoming!
    channel.emit('call.ring', ring('r1', 7))
    channel.ready({ ringing: [ring('r2', 7)] }, true)
    expect(incoming.getSnapshot()?.callId).toBe('r2')
    channel.ready({ ringing: [] }, true)
    expect(incoming.getSnapshot()).toBeNull()
  })

  it('пришедшие до создания адаптера (буфер сессии)', () => {
    const { controller } = directSetup({
      initialRinging: { ringing: [ring('r0', 7)], serverOffsetMs: 0 },
      ready: false,
    })
    expect(controller.incoming!.getSnapshot()?.callId).toBe('r0')
  })

  it('истекает по expires_at', async () => {
    const { channel, controller } = directSetup()
    channel.emit('call.ring', ring('r1', 7, 40))
    expect(controller.incoming!.getSnapshot()).not.toBeNull()
    await until(() => controller.incoming!.getSnapshot() === null, 500)
  })

  it('принять: call.accept синхронно, joining → active', async () => {
    const { channel, controller, phases } = directSetup()
    channel.emit('call.ring', ring('r1', 7))
    controller.incoming!.accept('r1')
    expect(channel.last('call.accept')?.payload).toEqual({ call_id: 'r1' })
    expect(controller.incoming!.getSnapshot()).toBeNull()
    expect(controller.getSnapshot()).toMatchObject({ phase: 'joining', kind: 'direct', chatId: 7 })
    channel.ack('call.accept', 'r1')
    channel.emit(
      'call.state',
      callState({
        call_id: 'r1',
        state: 'active',
        self_peer_id: 'pB',
        peers: [peer('pA', 2, 'Олег Ким'), peer('pB', 1, 'Анна')],
      }),
    )
    await until(() => controller.getSnapshot().phase === 'active')
    expect(controller.getSnapshot().title).toBe('Олег Ким')
    expect(phases).toEqual(['idle', 'joining', 'active'])
  })

  it('принять поверх звонка: без промежуточного итога старого', async () => {
    const { channel, controller, phases } = directSetup()
    // Уже в звонке c0.
    channel.emit(
      'call.state',
      callState({
        call_id: 'c0',
        chat_id: 8,
        kind: 'group',
        state: 'active',
        title: 'Группа',
        peers: [peer('pA', 1, 'Анна'), peer('pX', 3, 'Маша')],
      }),
    )
    await until(() => controller.getSnapshot().phase === 'active')
    channel.emit('call.ring', ring('r1', 7))
    controller.incoming!.accept('r1')
    // Сервер выводит из старого звонка, затем вводит в новый.
    channel.emit('call.peer.left', { call_id: 'c0', peer_id: 'pA', reason: 'left' })
    expect(controller.getSnapshot().phase).toBe('joining')
    channel.emit(
      'call.state',
      callState({
        call_id: 'r1',
        state: 'active',
        self_peer_id: 'pB',
        peers: [peer('pZ', 2, 'Олег Ким'), peer('pB', 1, 'Анна')],
      }),
    )
    await until(() => controller.getSnapshot().phase === 'active')
    expect(controller.getSnapshot().callId).toBe('r1')
    expect(phases).not.toContain('ended')
  })

  it('отклонить: call.decline, карточка исчезает', () => {
    const { channel, controller } = directSetup()
    channel.emit('call.ring', ring('r1', 7))
    controller.incoming!.decline('r1')
    expect(channel.last('call.decline')?.payload).toEqual({ call_id: 'r1' })
    expect(controller.incoming!.getSnapshot()).toBeNull()
  })

  it('ответ на вызов сообщается буферу ранних вызовов (accept и decline)', () => {
    const channel = new FakeChannel()
    const answered: string[] = []
    const controller = createCallController({
      engine: engineOn(channel.asSignaling()),
      channel: channel.asAdapterChannel(),
      guestLinks: null,
      onRingAnswered: (id) => answered.push(id),
    })
    cleanup.push(() => controller.dispose())
    channel.emit('call.ring', ring('r1', 7))
    channel.emit('call.ring', ring('r2', 8))
    controller.incoming!.decline('r1')
    controller.incoming!.accept('r2')
    expect(answered).toEqual(['r1', 'r2'])
  })
})

describe('отмена против новой попытки и принятия', () => {
  it('отменил, сразу вошёл в другой звонок: call.state отменённого раньше ack не пропускается', async () => {
    const { channel, engine, controller } = directSetup({ gate: true })
    controller.actions.invite(7)
    controller.actions.cancelInvite()
    controller.actions.join({ chatId: 8 }) // новая попытка до ответа на call.invite
    await settle()
    channel.emit('call.state', callState({ call_id: 'c9' })) // отменённый вызов, раньше ack
    await settle()
    expect(engine.store.getState().callId).not.toBe('c9')
    expect(channel.last('call.cancel')?.payload).toEqual({ call_id: 'c9' })
    channel.ack('call.invite', 'c9')
    await settle()
    expect(channel.requests.filter((r) => r.type === 'call.cancel')).toHaveLength(1)
    // Вход в группу идёт своим чередом
    const join = channel.last('call.join')!
    expect(join.payload).toEqual({ chat_id: 8 })
    channel.emit(
      'call.state',
      callState({ call_id: 'g8', chat_id: 8, kind: 'group', state: 'active', title: 'Группа' }),
    )
    join.resolve({ id: 'a-join', call_id: 'g8' })
    await until(() => controller.getSnapshot().phase === 'active')
    expect(controller.getSnapshot()).toMatchObject({ callId: 'g8', chatId: 8 })
  })

  it('call.cancel отклонён (вызов уже принят): место звонящего освобождается call.leave', async () => {
    const { channel, engine, controller } = directSetup({ gate: true })
    controller.actions.invite(7)
    controller.actions.cancelInvite()
    channel.ack('call.invite', 'c1')
    await settle(1)
    channel.last('call.cancel')!.reject({ code: 'call_ended', message: 'уже принят' })
    // Вызываемый успел принять: call.state звонка до движка не доходит (фильтр).
    channel.emit('call.state', callState({ state: 'active' }))
    await settle()
    expect(engine.store.getState().phase).toBe('idle')
    expect(channel.last('call.leave')?.payload).toEqual({ call_id: 'c1' })
    expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'cancelled' })
  })
})

for (const order of ['call.state → ack', 'ack → call.state'] as const) {
  describe(`с фильтром канала, порядок ${order}`, () => {
    /** Ответ на команду: call.state и ack в заданном порядке. */
    async function answer(channel: FakeChannel, type: string, st: CallState) {
      const req = channel.last(type)!
      if (order === 'call.state → ack') {
        channel.emit('call.state', st)
        req.resolve({ id: `a-${type}`, call_id: st.call_id })
      } else {
        req.resolve({ id: `a-${type}`, call_id: st.call_id })
        await settle(1)
        channel.emit('call.state', st)
      }
      await settle()
    }

    it('личный вызов: ringing, затем active', async () => {
      const { channel, controller, phases } = directSetup({ gate: true })
      controller.actions.invite(7)
      await answer(channel, 'call.invite', callState())
      expect(controller.getSnapshot()).toMatchObject({ phase: 'ringing', callId: 'c1' })
      channel.emit('call.peer.joined', { call_id: 'c1', peer: peer('pB', 2, 'Олег Ким') })
      channel.emit(
        'call.state',
        callState({ state: 'active', peers: [peer('pA', 1, 'Анна'), peer('pB', 2, 'Олег Ким')] }),
      )
      await until(() => controller.getSnapshot().phase === 'active')
      expect(phases).toEqual(['idle', 'ringing', 'active'])
    })

    it('принятие входящего: joining → active', async () => {
      const { channel, controller, phases } = directSetup({ gate: true })
      channel.emit('call.ring', ring('r1', 7))
      controller.incoming!.accept('r1')
      await answer(
        channel,
        'call.accept',
        callState({
          call_id: 'r1',
          state: 'active',
          self_peer_id: 'pB',
          peers: [peer('pA', 2, 'Олег Ким'), peer('pB', 1, 'Анна')],
        }),
      )
      await until(() => controller.getSnapshot().phase === 'active')
      expect(phases).toEqual(['idle', 'joining', 'active'])
    })

    it('отмена до ответа: движок не входит, call.cancel один', async () => {
      const mic = vi.spyOn(fakeDevices, 'getUserMedia')
      cleanup.push(() => mic.mockRestore())
      const { channel, engine, controller } = directSetup({ gate: true })
      controller.actions.invite(7)
      controller.actions.cancelInvite()
      await answer(channel, 'call.invite', callState({ call_id: 'c9' }))
      expect(engine.store.getState().phase).toBe('idle')
      expect(mic).not.toHaveBeenCalled()
      expect(controller.getSnapshot()).toMatchObject({ phase: 'ended', endReason: 'cancelled' })
      expect(channel.requests.filter((r) => r.type === 'call.cancel')).toHaveLength(1)
    })
  })
}

describe('чат звонка на управляемом канале', () => {
  it('ошибка отправки — failed; после повторного входа неподтверждённое — failed', async () => {
    const { channel, controller } = directSetup()
    channel.emit(
      'call.state',
      callState({ kind: 'group', chat_id: 8, state: 'active', title: 'Группа' }),
    )
    await until(() => controller.getSnapshot().phase === 'active')
    controller.actions.sendChatMessage('раз')
    channel.last('call.chat.send')!.reject({ code: 'internal', message: 'x' })
    await settle(1)
    expect(controller.getSnapshot().chat.messages[0]?.status).toBe('failed')
    controller.actions.sendChatMessage('два')
    channel.emit(
      'call.state',
      callState({
        kind: 'group',
        chat_id: 8,
        state: 'active',
        title: 'Группа',
        self_peer_id: 'pA2',
        peers: [peer('pA2', 1, 'Анна')],
      }),
    )
    expect(controller.getSnapshot().chat.messages.map((m) => m.status)).toEqual([
      'failed',
      'failed',
    ])
  })

  it('гостевая ссылка из call.state и call.guest_link; в личном — null', async () => {
    const { channel, controller } = directSetup()
    channel.emit(
      'call.state',
      callState({
        kind: 'group',
        chat_id: 8,
        state: 'active',
        title: 'Группа',
        guest_link: { token: 't', url: 'https://x/g/t' },
      }),
    )
    await until(() => controller.getSnapshot().phase === 'active')
    expect(controller.getSnapshot().guestLink).toEqual({ url: 'https://x/g/t' })
    channel.emit('call.guest_link', { call_id: 'c1', link: null })
    expect(controller.getSnapshot().guestLink).toBeNull()
  })
})
