// Разбор кадров сервера. Таблица ROUTES перечисляет все типы `ServerMessage` из
// контракта: появится новый тип — сборка упадёт, пока его не добавят сюда.

import type { ServerMessage, ServerType } from './types'

/**
 * Куда идёт кадр:
 * - `ready` — открывает соединение (статус `open`) и вызывает `onReady`;
 * - `event` — подписчикам `on(type)`;
 * - `ack` / `error` — ожидающему `request` с тем же `id` (`error` без `id` — подписчикам);
 * - `pong` — только пульсу.
 */
export type Route = 'ready' | 'event' | 'ack' | 'error' | 'pong'

export const ROUTES = {
  ready: 'ready',
  'message.new': 'event',
  'message.reaction': 'event',
  'chat.read': 'event',
  'chat.typing': 'event',
  'presence.snapshot': 'event',
  'presence.changed': 'event',
  'chat.created': 'event',
  'chat.updated': 'event',
  'chat.removed': 'event',
  'call.summary': 'event',
  'call.ring': 'event',
  'call.state': 'event',
  'call.peer.joined': 'event',
  'call.peer.updated': 'event',
  'call.peer.left': 'event',
  'call.screen': 'event',
  'call.signal': 'event',
  'call.chat': 'event',
  'call.guest_link': 'event',
  'call.ended': 'event',
  ack: 'ack',
  error: 'error',
  pong: 'pong',
  // satisfies проверяет в обе стороны: нет ни пропущенных типов, ни лишних ключей.
} as const satisfies Record<ServerType, Route>

export type ParseResult =
  | { ok: true; frame: ServerMessage; route: Route }
  | { ok: false; reason: 'not_text' | 'bad_json' | 'bad_shape' | 'unknown_type'; type?: string }

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

/**
 * Кадр сервера из строки провода. Проверяет только конверт (`type` из контракта,
 * `payload` — объект); полезную нагрузку не валидирует — за неё отвечает сервер,
 * а её соответствие схеме проверяют контрактные тесты бэкенда.
 */
export function parseServerFrame(data: unknown): ParseResult {
  if (typeof data !== 'string') return { ok: false, reason: 'not_text' }
  let raw: unknown
  try {
    raw = JSON.parse(data)
  } catch {
    return { ok: false, reason: 'bad_json' }
  }
  if (!isObject(raw) || typeof raw.type !== 'string' || !isObject(raw.payload)) {
    return { ok: false, reason: 'bad_shape' }
  }
  const type = raw.type
  if (!Object.hasOwn(ROUTES, type)) return { ok: false, reason: 'unknown_type', type }
  return {
    ok: true,
    frame: raw as unknown as ServerMessage,
    route: ROUTES[type as ServerType],
  }
}
