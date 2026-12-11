// «Печатает…»: отправка своего кадра `typing` (не чаще раза в 3 с на чат) и учёт чужих
// `chat.typing` (гаснут через 5 с без повтора). Правила — api/PROTOCOL.md §1 «Лимиты».

import { useSyncExternalStore } from 'react'
import { realtime, tapFrames } from './realtime'

/** Не чаще одного кадра `typing` на чат за этот интервал, мс. */
export const TYPING_SEND_INTERVAL_MS = 3000
/** Через сколько «печатает…» гаснет без повтора, мс. */
export const TYPING_TTL_MS = 5000

const EMPTY: number[] = []

/** Кто печатает: чат → пользователь → таймер погасания. */
const typing = new Map<number, Map<number, ReturnType<typeof setTimeout>>>()
/** Неизменяемые снимки для useSyncExternalStore: новый массив только при изменении. */
const snapshots = new Map<number, number[]>()
const listeners = new Set<() => void>()
const lastSent = new Map<number, number>()
/** Текущий пользователь из `ready.user_id`: его кадры не показываются. */
let meId: number | null = null

function publish(chatId: number): void {
  const users = typing.get(chatId)
  if (users && users.size > 0) snapshots.set(chatId, [...users.keys()])
  else snapshots.delete(chatId)
  for (const fn of [...listeners]) fn()
}

function stop(chatId: number, userId: number): void {
  const users = typing.get(chatId)
  const timer = users?.get(userId)
  if (!users || timer === undefined) return
  clearTimeout(timer)
  users.delete(userId)
  if (users.size === 0) typing.delete(chatId)
  publish(chatId)
}

function start(chatId: number, userId: number): void {
  if (userId === meId) return
  let users = typing.get(chatId)
  if (!users) {
    users = new Map()
    typing.set(chatId, users)
  }
  const prev = users.get(userId)
  if (prev !== undefined) clearTimeout(prev)
  users.set(
    userId,
    setTimeout(() => stop(chatId, userId), TYPING_TTL_MS),
  )
  if (prev === undefined) publish(chatId)
}

function clearAll(): void {
  for (const users of typing.values()) for (const timer of users.values()) clearTimeout(timer)
  const chats = [...typing.keys()]
  typing.clear()
  lastSent.clear()
  for (const chatId of chats) publish(chatId)
}

tapFrames((frame) => {
  switch (frame.type) {
    case 'ready':
      meId = frame.payload.user_id
      // После обрыва «печатает…» могло устареть — начинаем с чистого листа.
      clearAll()
      break
    case 'chat.typing':
      start(frame.payload.chat_id, frame.payload.user_id)
      break
    case 'message.new':
      // Сообщение пришло — автор больше не печатает.
      stop(frame.payload.message.chat_id, frame.payload.message.author_id)
      break
  }
}, resetTyping)

/** Сбросить «печатает…» и текущего пользователя (выход из сессии). */
export function resetTyping(): void {
  meId = null
  clearAll()
}

/**
 * Сообщить, что я печатаю в чате: шлёт кадр `typing` не чаще раза в 3 с на чат.
 * Вызывать на каждый ввод в поле сообщения — лишние вызовы отбрасываются здесь.
 */
export function notifyTyping(chatId: number): void {
  const now = Date.now()
  const last = lastSent.get(chatId)
  if (last !== undefined && now - last < TYPING_SEND_INTERVAL_MS) return
  if (realtime.send({ type: 'typing', payload: { chat_id: chatId } })) lastSent.set(chatId, now)
}

function subscribe(fn: () => void): () => void {
  listeners.add(fn)
  return () => {
    listeners.delete(fn)
  }
}

/** Кто сейчас печатает в чате (id пользователей, без меня); пустой массив — никто. */
export function getTypingUsers(chatId: number): number[] {
  return snapshots.get(chatId) ?? EMPTY
}

/** Хук: кто печатает в чате. Ссылка на массив меняется только при изменении состава. */
export function useTypingUsers(chatId: number | null | undefined): number[] {
  return useSyncExternalStore(subscribe, () =>
    chatId == null ? EMPTY : (snapshots.get(chatId) ?? EMPTY),
  )
}
