// Хуки React поверх слоя живых событий. Обработчик хранится в ref: подписка не
// пересоздаётся при каждом рендере, а вызывается всегда свежий обработчик.

import { useEffect, useLayoutEffect, useRef, useSyncExternalStore } from 'react'
import {
  realtime,
  type EventHandler,
  type ReadyHandler,
  type RealtimeStatus,
  type ServerEventType,
} from './realtime'

/** Подписка компонента на кадры сервера одного типа. */
export function useRealtimeEvent<T extends ServerEventType>(
  type: T,
  handler: EventHandler<T>,
): void {
  const ref = useRef(handler)
  useLayoutEffect(() => {
    ref.current = handler
  })
  useEffect(() => realtime.on(type, (payload, info) => ref.current(payload, info)), [type])
}

/** Подписка компонента на `ready` (вход и восстановление связи). */
export function useRealtimeReady(handler: ReadyHandler): void {
  const ref = useRef(handler)
  useLayoutEffect(() => {
    ref.current = handler
  })
  useEffect(() => realtime.onReady((ready, info) => ref.current(ready, info)), [])
}

/** Статус связи: `connecting` | `online` | `reconnecting` | `offline`. */
export function useRealtimeStatus(): RealtimeStatus {
  return useSyncExternalStore(realtime.onStatus, realtime.status)
}
