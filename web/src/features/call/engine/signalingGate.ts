// Сигнальный канал движка с фильтром `call.state`. Адаптер отсекает им кадры отменённых
// личных вызовов: иначе движок подхватил бы такой `call.state` (комната, запрос микрофона),
// хотя пользователь уже нажал «Отменить». Остальные кадры и команды идут как есть.

import type { CallState } from '@/api/generated/ws'
import type { SignalingChannel } from '@/rtc'

export interface SignalingGate {
  /** Канал для `createCallEngine({ signaling })`. */
  readonly signaling: SignalingChannel
  /** Фильтр ставит адаптер: `true` — кадр `call.state` до движка не доходит. */
  setFilter(drop: ((state: CallState) => boolean) | null): void
}

export function gateSignaling(channel: SignalingChannel): SignalingGate {
  let drop: ((state: CallState) => boolean) | null = null
  const signaling: SignalingChannel = {
    on: (type, handler) =>
      type === 'call.state'
        ? channel.on(type, (payload: unknown) => {
            if (!drop?.(payload as CallState)) handler(payload)
          })
        : channel.on(type, handler),
    send: (frame) => channel.send(frame),
    request: channel.request.bind(channel) as SignalingChannel['request'],
    onReady: (handler) => channel.onReady(handler),
  }
  if (channel.status) signaling.status = () => channel.status!()
  if (channel.subscribeStatus) {
    signaling.subscribeStatus = (handler) => channel.subscribeStatus!(handler)
  }
  return {
    signaling,
    setFilter: (fn) => {
      drop = fn
    },
  }
}
