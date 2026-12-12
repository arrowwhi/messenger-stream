// Сценарии подставного WebSocket: кнопки dev-панели и `window.__ws`. Действия
// собеседника идут через db (как будто он сделал их по REST) — кадры получаются тем же
// путём, что и в жизни: db → bus → подставной сервер → клиент.

import type { Emoji } from '../../api/generated/ws'
import { ws } from '../../ws'
import { db } from '../db'
import { guests } from '../guests'
import { contactsOf, isOnline } from './presence'
import {
  BAD_GUEST_TOKEN,
  closeAll,
  closeGuests,
  guestCallIds,
  ring,
  sendToGuests,
  sendToUser,
  setPresence,
} from './server'
import { setTransport, transport, type Transport } from './socket'

const PHRASES = [
  'Привет! Ты тут?',
  'Посмотри, что я нашёл 👀',
  'Созвонимся вечером?',
  'Ок, договорились',
  'Ха-ха, отлично',
]
const EMOJIS: Emoji[] = ['👍', '❤️', '😂', '😮', '🔥']

function pick<T>(items: readonly T[]): T {
  return items[Math.floor(Math.random() * items.length)]!
}

function me(): number {
  const id = db.currentUserId()
  if (id === null) throw new Error('Никто не вошёл: войдите, чтобы проверить сценарий')
  return id
}

/** Чат для сценария: открытый на экране (`/chats/:id`), иначе верхний в списке. */
function targetChat(viewerId: number, kind?: 'direct') {
  const match = /^\/chats\/(\d+)/.exec(window.location.pathname)
  const openId = match ? Number(match[1]) : null
  const chats = db.chats(viewerId).filter((c) => (kind ? c.type === kind : true))
  const chat = chats.find((c) => c.id === openId) ?? chats[0]
  if (!chat) throw new Error('Нет подходящего чата для сценария')
  return chat
}

/** Собеседник в чате: в личном — peer, в группе — случайный другой участник. */
function peerOf(viewerId: number, chatId: number): number {
  const others = db.memberIds(chatId).filter((id) => id !== viewerId)
  if (others.length === 0) throw new Error(`В чате ${chatId} нет собеседника`)
  return pick(others)
}

/**
 * Сосед для сценария присутствия с нужным статусом: из открытого (или верхнего) чата,
 * иначе любой сосед по чатам.
 */
function presencePeer(viewerId: number, wantOnline: boolean): number {
  const chat = targetChat(viewerId)
  const fits = (id: number) => id !== viewerId && isOnline(id) === wantOnline
  const contacts = contactsOf(viewerId)
  const inChat = db.memberIds(chat.id).filter((id) => fits(id) && contacts.includes(id))
  const any = contacts.filter(fits)
  const list = inChat.length > 0 ? inChat : any
  if (list.length === 0) {
    throw new Error(
      wantOnline ? 'Все соседи по чатам уже вне сети' : 'Все соседи по чатам уже в сети',
    )
  }
  return pick(list)
}

function lastMessage(chatId: number, viewerId: number, onlyText: boolean) {
  const all = db.messages(chatId, viewerId)
  const list = onlyText ? all.filter((m) => m.kind === 'text') : all
  return list.at(-1)
}

export const scenarios = {
  /** Собеседник написал в открытый (или верхний) чат. */
  peerMessage(): void {
    const viewer = me()
    const chat = targetChat(viewer)
    db.addMessage(chat.id, peerOf(viewer, chat.id), pick(PHRASES))
  },

  /** Собеседник поставил реакцию на последнее текстовое сообщение. */
  peerReaction(): void {
    const viewer = me()
    const chat = targetChat(viewer)
    const message = lastMessage(chat.id, viewer, true)
    if (!message) throw new Error('В чате нет текстовых сообщений')
    db.setReaction(message.id, peerOf(viewer, chat.id), pick(EMOJIS))
  },

  /** Собеседник прочитал чат до последнего сообщения. */
  peerRead(): void {
    const viewer = me()
    const chat = targetChat(viewer)
    const message = lastMessage(chat.id, viewer, false)
    if (!message) throw new Error('В чате нет сообщений')
    db.markRead(chat.id, peerOf(viewer, chat.id), message.id)
  },

  /** Собеседник печатает (`chat.typing`; «печатает…» гаснет через 5 с без повтора). */
  peerTyping(): void {
    const viewer = me()
    const chat = targetChat(viewer)
    sendToUser(viewer, {
      type: 'chat.typing',
      payload: { chat_id: chat.id, user_id: peerOf(viewer, chat.id) },
    })
  },

  /** Собеседник вошёл в сеть (`presence.changed {online: true}`). */
  peerOnline(): number {
    const userId = presencePeer(me(), false)
    setPresence(userId, true)
    return userId
  },

  /** Собеседник вышел из сети (`presence.changed {online: false}`; пауза уже прошла). */
  peerOffline(): number {
    const userId = presencePeer(me(), true)
    setPresence(userId, false)
    return userId
  },

  /** Входящий вызов в личном чате (`call.ring`, звонит 45 с; звонящего нет — принятие сразу завершает звонок). */
  incomingCall(): void {
    const viewer = me()
    const chat = targetChat(viewer, 'direct')
    ring(chat.id, peerOf(viewer, chat.id), viewer)
  },

  /** Обрыв связи (1006): клиент переподключится и получит ready с recovered: true. */
  drop(): void {
    closeAll(1006)
  },

  /** Сессия истекла: выход в подставном мире и закрытие 4401. */
  authLost(): void {
    db.setCurrentUser(null)
  },

  /** Слишком много команд (4429): повтор не раньше чем через 10 с. */
  rateLimited(): void {
    closeAll(4429, 'rate limited')
  },

  /** Подключиться гостем (`/ws/guest` + `guest.auth`); `bad` — неверный токен (4401). */
  guest(token = 'mock-guest-token'): void {
    ws.connectGuest(token)
  },

  /** Гость с неверным токеном — закрытие 4401. */
  guestBadToken(): void {
    ws.connectGuest(BAD_GUEST_TOKEN)
  },

  /**
   * Звонок по гостевой ссылке закончился (`/g/demo` по умолчанию): гостям — `call.ended`,
   * затем, как у настоящего сервера, закрытие 4401; ссылка и токены гаснут
   * (переподключение — 4401, превью — 404).
   */
  guestCallEnded(link = 'demo'): void {
    for (const { guestToken, callId, chatId } of guests.end(link)) {
      sendToGuests(
        { type: 'call.ended', payload: { call_id: callId, chat_id: chatId, reason: 'ended' } },
        guestToken,
      )
      closeGuests(4401, 'call ended', guestToken)
    }
  },

  /**
   * Гость сам вышел из звонка так, как это сделает настоящий адаптер звонка: `call.leave` по
   * `/ws/guest` → `call.peer.left {left}` о себе, `ack`, закрытие 4401, токен гаснет.
   * Подставной контроллер гостя `call.leave` по WebSocket не шлёт — кнопка «Выйти» на экране
   * звонка завершает его локально, поэтому путь с закрытием сервером проверяется здесь.
   */
  guestLeave(): void {
    const callId = guestCallIds()[0]
    if (!callId) throw new Error('Нет гостя в звонке: откройте /g/demo и войдите')
    ws.request('call.leave', { call_id: callId }).catch((err: unknown) =>
      console.warn('[mock] guest call.leave failed:', err instanceof Error ? err.message : err),
    )
  },

  /** Гость вытеснен вторым соединением с тем же токеном (4409). */
  guestReplaced(): void {
    closeGuests(4409, 'replaced')
  },

  /** Отозвать гостевую ссылку: вошедшие остаются, новый вход — 404. */
  guestRevokeLink(link = 'demo'): void {
    guests.revoke(link)
  },

  /** Гостевые ссылки снова как в начале (отозванные и закончившиеся работают). */
  guestResetLinks(): void {
    guests.reset()
  },

  /** Вернуться к соединению пользователя (после сценария гостя). */
  user(): void {
    ws.connectUser()
  },
}

export type ScenarioName = keyof typeof scenarios

/** Транспорт WebSocket в подставном режиме; смена перезагружает страницу. */
export const wsTransport = {
  get(): Transport {
    return transport()
  },
  set(value: Transport): void {
    setTransport(value)
    window.location.reload()
  },
}
