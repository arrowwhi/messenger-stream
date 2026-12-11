// Хуки React поверх клиента. Обработчики держатся в ref: подписка не пересоздаётся
// на каждый рендер, а вызывается всегда свежая функция.

import { useEffect, useLayoutEffect, useRef } from 'react'
import { useStore } from 'zustand'
import { client } from './instance'
import type { PayloadOf, ReadyHandler, ServerType, WsStatus } from './types'

/** Текущее состояние соединения. */
export function useWsStatus(): WsStatus {
  return useStore(client.store, (s) => s.status)
}

/** Подписка на кадры сервера одного типа на время жизни компонента. */
export function useWsEvent<T extends ServerType>(
  type: T,
  handler: (payload: PayloadOf<T>) => void,
): void {
  const ref = useRef(handler)
  useLayoutEffect(() => {
    ref.current = handler
  })
  useEffect(() => client.on(type, (payload) => ref.current(payload)), [type])
}

/** Подписка на каждый `ready` (`recovered: true` — после восстановления связи). */
export function useWsReady(handler: ReadyHandler): void {
  const ref = useRef(handler)
  useLayoutEffect(() => {
    ref.current = handler
  })
  useEffect(() => client.onReady((ready, info) => ref.current(ready, info)), [])
}
