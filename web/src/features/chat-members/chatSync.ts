// Единственная точка стыка Ф6 со списком чатов (entities/chat) и слоем событий
// (shared/realtime) — владелец обоих Ф4. Экраны новых чатов, сведений о чате и участников
// обращаются к хранилищу чатов и событиям только через этот модуль: если имена у Ф4
// поменяются, правка будет здесь.
//
// ВРЕМЕННО: пока ветки Ф4 нет в main, функции — заглушки (хранилища чатов и событий ещё
// не существует). После перебазирования на ветку Ф4 тела заменяются на вызовы
// useChatsStore и realtime.on / realtime.onReady.

import type { S } from '@/api'

type Unsubscribe = () => void

/** Положить чат в список чатов (после ответа REST: создание, переименование, передача). */
export function upsertChat(chat: S['Chat']): void {
  void chat
}

/** Убрать чат из списка (вышел из группы, удалили). */
export function removeChat(chatId: number): void {
  void chatId
}

/** Чат из списка, если он там уже есть, — чтобы показать сведения без ожидания REST. */
export function getCachedChat(chatId: number): S['Chat'] | undefined {
  void chatId
  return undefined
}

/** Сервер сообщил, что свойства чата изменились (название, состав, владелец). */
export function onChatUpdated(fn: (chat: S['Chat']) => void): Unsubscribe {
  void fn
  return () => undefined
}

/** Текущий пользователь больше не видит чат (удалён из группы или вышел). */
export function onChatRemoved(fn: (chatId: number) => void): Unsubscribe {
  void fn
  return () => undefined
}

/**
 * Связь с сервером восстановилась после обрыва: события за время обрыва могли
 * потеряться — данные нужно перезапросить по REST.
 */
export function onRecovered(fn: () => void): Unsubscribe {
  void fn
  return () => undefined
}
