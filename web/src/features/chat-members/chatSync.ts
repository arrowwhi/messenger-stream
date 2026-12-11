// Единственная точка стыка Ф6 со списком чатов (entities/chat) и слоем живых событий
// (shared/realtime) — владелец обоих Ф4. «Новый чат», «Создание группы», сведения о чате
// и хранилище участников обращаются к ним только через этот модуль: если у Ф4 поменяются
// имена или форма событий, правка будет здесь.

import type { S } from '@/api'
import {
  getChat,
  removeChat as removeFromList,
  upsertChat as upsertIntoList,
} from '@/entities/chat'
import { realtime } from '@/shared/realtime'

type Unsubscribe = () => void

/** Положить чат в список чатов (после ответа REST: создание, переименование, передача). */
export function upsertChat(chat: S['Chat']): void {
  upsertIntoList(chat)
}

/** Убрать чат из списка (вышел из группы). */
export function removeChat(chatId: number): void {
  removeFromList(chatId)
}

/** Чат из списка, если он там уже есть, — чтобы показать сведения без ожидания REST. */
export function getCachedChat(chatId: number): S['Chat'] | undefined {
  return getChat(chatId)
}

/**
 * Сервер сообщил, что свойства чата изменились (название, состав, владелец): кадр
 * `chat.updated`. Удаление другого участника приходит этим же кадром.
 */
export function onChatUpdated(fn: (chat: S['Chat']) => void): Unsubscribe {
  return realtime.on('chat.updated', ({ chat }) => fn(chat))
}

/** Текущий пользователь больше не видит чат (удалён из группы или вышел): `chat.removed`. */
export function onChatRemoved(fn: (chatId: number) => void): Unsubscribe {
  return realtime.on('chat.removed', ({ chat_id }) => fn(chat_id))
}

/**
 * Связь с сервером восстановилась после обрыва (`ready` с `recovered`): события за
 * время обрыва могли потеряться — данные нужно перезапросить по REST.
 */
export function onRecovered(fn: () => void): Unsubscribe {
  return realtime.onReady((_ready, { recovered }) => {
    if (recovered) fn()
  })
}
