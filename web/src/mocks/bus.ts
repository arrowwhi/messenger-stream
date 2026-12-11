// Шина фактов подставного сервера. Хранилище (db.ts) сообщает в неё, что изменилось,
// а части подставного сервера (REST, WebSocket, инструменты) подписываются и решают,
// что из этого показать клиенту. Доставка синхронная, в порядке подписки.

import type { components } from '../api/generated/rest'
import type { Scenario } from './db'

type S = components['schemas']

/**
 * События шины. Сообщения в событиях «нейтральные»: `Reaction.mine` = false,
 * глазами конкретного получателя их делает `withViewer` из db.ts.
 */
export interface MockEvents {
  /** Сменился текущий пользователь (вход, выход); null — никто не вошёл. */
  'session.changed': { userId: number | null }
  /** Новое сообщение. При повторе с тем же client_id НЕ шлётся. */
  'message.created': { chatId: number; message: S['Message'] }
  /** Изменились реакции сообщения; `message` — сообщение целиком после изменения. */
  'reaction.changed': { chatId: number; message: S['Message'] }
  /** Указатель прочтения пользователя сдвинулся вперёд. */
  'chat.read': { chatId: number; userId: number; messageId: number }
  /** Чат стал виден пользователям `userIds` (например, собеседнику после первого сообщения). */
  'chat.created': { chatId: number; userIds: number[] }
  /** Изменились свойства чата (название, состав, владелец). */
  'chat.updated': { chatId: number }
  /** Пользователь больше не видит чат (удалён из группы или вышел). */
  'chat.removed': { chatId: number; userId: number }
  /** Данные заменены заново по сценарию. */
  'db.reset': { scenario: Scenario }
}

type Handler<K extends keyof MockEvents> = (payload: MockEvents[K]) => void

const handlers = new Map<keyof MockEvents, Set<Handler<never>>>()

export const bus = {
  /** Подписывает на событие; возвращает функцию отписки. */
  on<K extends keyof MockEvents>(type: K, fn: Handler<K>): () => void {
    let set = handlers.get(type)
    if (!set) {
      set = new Set()
      handlers.set(type, set)
    }
    const stored = fn as Handler<never>
    set.add(stored)
    return () => {
      set.delete(stored)
    }
  },

  /**
   * Синхронно вызывает подписчиков. Исключение одного подписчика пишется в консоль
   * и не мешает остальным. Подписка или отписка во время рассылки действует со
   * следующего события.
   */
  emit<K extends keyof MockEvents>(type: K, payload: MockEvents[K]): void {
    const set = handlers.get(type)
    if (!set) return
    for (const fn of [...set] as Handler<K>[]) {
      try {
        fn(payload)
      } catch (err) {
        console.error(`[mock] ${type} handler failed`, err)
      }
    }
  },
}
