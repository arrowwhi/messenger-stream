// Источник событий для слоя чатов `shared/realtime` (Ф4): экраны чатов ходят через
// его фасад, а он получает кадры отсюда. Форма структурно совпадает с `RealtimeSource`
// Ф4, поэтому импорта из `shared/realtime` нет:
//   subscribe(fn(frame, {recovered})) — все кадры-события в порядке провода
//     (`ready`, `message.*`, `chat.*`, `call.*`, `error` без id; без `ack` и `pong`);
//   send(frame) → boolean — без очереди;
//   status() / onStatus(fn) — `open` → 'online'; `idle` / `connecting` → 'connecting'
//     (первое подключение, баннера «нет связи» нет); `reconnecting` / `offline` /
//     `closed` → 'reconnecting' (связь была и пропала; `closed` — повтора не будет, но
//     событий тоже нет, и экран должен это показать).
// Подключение: `connectRealtimeSource(wsRealtimeSource)` в app/session/sessionEffects.ts.

import type { FrameHandler } from './client'
import { client } from './instance'
import type { ClientMessage, WsStatus } from './types'

export type RealtimeSourceStatus = 'connecting' | 'online' | 'reconnecting'

export function toRealtimeStatus(status: WsStatus): RealtimeSourceStatus {
  switch (status.kind) {
    case 'open':
      return 'online'
    case 'idle':
    case 'connecting':
      return 'connecting'
    default:
      return 'reconnecting'
  }
}

export const wsRealtimeSource = {
  subscribe(fn: FrameHandler): () => void {
    return client.onFrame(fn)
  },
  send(frame: ClientMessage): boolean {
    return client.send(frame)
  },
  status(): RealtimeSourceStatus {
    return toRealtimeStatus(client.status())
  },
  onStatus(fn: (status: RealtimeSourceStatus) => void): () => void {
    let last = toRealtimeStatus(client.status())
    return client.subscribeStatus((s) => {
      const next = toRealtimeStatus(s)
      if (next === last) return
      last = next
      fn(next)
    })
  },
}
