// Подставной источник живых событий: переводит факты шины (mocks/bus.ts) в кадры сервера
// (api/PROTOCOL.md) глазами текущего пользователя и подключает их к shared/realtime.
// Вызывается из mocks/index.ts только в `npm run dev:mock`.
//
// Временный: когда появится клиент WebSocket (Ф2) со своим подставным сервером, эту папку
// удаляет тот, кто сливается вторым (см. shared/realtime/index.ts).
//
// В консоли: `__stream.live.emit({ type: 'chat.typing', payload: { chat_id: 10, user_id: 2 } })`
// — любой кадр сервера («печатает…», «идёт звонок»); `__stream.live.setStatus('reconnecting')`
// — имитация обрыва связи (баннер «Нет соединения»), `'online'` — восстановление.

import type { S } from '../../api/contract'
import type {
  Chat as WireChat,
  Message as WireMessage,
  ServerMessage,
} from '../../api/generated/ws'
import {
  connectRealtimeSource,
  type FrameInfo,
  type RealtimeSource,
  type SourceStatus,
} from '../../shared/realtime'
import { bus } from '../bus'
import { db, withViewer } from '../db'
import type { StreamDevTools } from '../rest/setup'

/** Инструменты живых событий в консоли (`window.__stream.live`). */
export interface LiveDevTools {
  /** Отправить клиенту любой кадр сервера; `recovered` — как после восстановления связи. */
  emit(frame: ServerMessage, recovered?: boolean): void
  /** Статус соединения: `'reconnecting'` — обрыв, `'online'` — связь есть. */
  setStatus(status: SourceStatus): void
}

declare module '../rest/setup' {
  interface StreamDevTools {
    live?: LiveDevTools
  }
}

// Типы REST и WebSocket сгенерированы разными генераторами: для `minItems: 1`
// json-schema-to-typescript даёт кортеж `[number, ...number[]]`, openapi-typescript —
// `number[]`. Данные одни и те же (db.ts хранит их по контракту), поэтому приведение.
const wireChat = (chat: S['Chat']) => chat as WireChat
const wireMessage = (message: S['Message']) => message as WireMessage

type FrameListener = (frame: ServerMessage, info: FrameInfo) => void

const frameListeners = new Set<FrameListener>()
const statusListeners = new Set<(status: SourceStatus) => void>()
let status: SourceStatus = 'online'

function emit(frame: ServerMessage, recovered = false): void {
  for (const fn of [...frameListeners]) fn(frame, { recovered })
}

function setStatus(next: SourceStatus): void {
  if (next === status) return
  const wasDown = status === 'reconnecting'
  status = next
  for (const fn of [...statusListeners]) fn(next)
  // Как у настоящего сервера: после переподключения первым приходит `ready`.
  if (wasDown && next === 'online') emitReady(true)
}

function emitReady(recovered: boolean): void {
  const me = db.currentUserId()
  if (me === null) return
  emit(
    {
      type: 'ready',
      payload: {
        user_id: me,
        peer: null,
        server_time: new Date().toISOString(),
        calls: [],
        ringing: [],
      },
    },
    recovered,
  )
}

/** Текущий пользователь, если он участник чата; иначе null (кадр ему не положен). */
function memberViewer(chatId: number): number | null {
  const me = db.currentUserId()
  if (me === null) return null
  try {
    return db.memberIds(chatId).includes(me) ? me : null
  } catch {
    return null
  }
}

const source: RealtimeSource = {
  subscribe(fn) {
    frameListeners.add(fn)
    return () => {
      frameListeners.delete(fn)
    }
  },
  // Эфемерные кадры клиента (`typing`) подставному миру некому доставить.
  send: () => false,
  status: () => status,
  onStatus(fn) {
    statusListeners.add(fn)
    return () => {
      statusListeners.delete(fn)
    }
  },
}

/** Окно разработчика: `live` добавляется к `__stream`, кто бы и когда его ни присвоил. */
function exposeDevTools(live: LiveDevTools): void {
  let current = window.__stream
  if (current) current.live = live
  Object.defineProperty(window, '__stream', {
    configurable: true,
    get: () => current,
    set(value: StreamDevTools | undefined) {
      current = value ? { ...value, live } : value
    },
  })
}

export function setup(): void {
  bus.on('message.created', ({ chatId, message }) => {
    const me = memberViewer(chatId)
    if (me === null) return
    emit({ type: 'message.new', payload: { message: wireMessage(withViewer(message, me)) } })
  })

  bus.on('chat.read', ({ chatId, userId, messageId }) => {
    if (memberViewer(chatId) === null) return
    emit({
      type: 'chat.read',
      payload: { chat_id: chatId, user_id: userId, last_read_message_id: messageId },
    })
  })

  bus.on('reaction.changed', ({ chatId, message }) => {
    const me = memberViewer(chatId)
    if (me === null) return
    emit({
      type: 'message.reaction',
      payload: {
        chat_id: chatId,
        message_id: message.id,
        reactions: wireMessage(withViewer(message, me)).reactions,
      },
    })
  })

  bus.on('chat.created', ({ chatId, userIds }) => {
    const me = db.currentUserId()
    if (me === null || !userIds.includes(me)) return
    const chat = db.chat(me, chatId)
    if (chat) emit({ type: 'chat.created', payload: { chat: wireChat(chat) } })
  })

  bus.on('chat.updated', ({ chatId }) => {
    const me = db.currentUserId()
    const chat = me === null ? undefined : db.chat(me, chatId)
    if (chat) emit({ type: 'chat.updated', payload: { chat: wireChat(chat) } })
  })

  bus.on('chat.removed', ({ chatId, userId }) => {
    const me = db.currentUserId()
    if (me === null) return
    if (userId === me) {
      emit({ type: 'chat.removed', payload: { chat_id: chatId } })
      return
    }
    const chat = db.chat(me, chatId)
    if (chat) emit({ type: 'chat.updated', payload: { chat: wireChat(chat) } })
  })

  // Данные заменены целиком — как восстановление после обрыва: клиент всё перечитывает.
  bus.on('db.reset', () => emitReady(true))

  bus.on('session.changed', ({ userId }) => {
    if (userId !== null) emitReady(false)
  })

  connectRealtimeSource(source)
  // Сессия восстановлена из sessionStorage (перезагрузка страницы) — как новое соединение.
  emitReady(false)

  exposeDevTools({ emit, setStatus })
  console.info('[mock] live events are mocked; tools: window.__stream.live (emit, setStatus)')
}
