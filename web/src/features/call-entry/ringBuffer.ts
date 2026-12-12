// Входящие вызовы до загрузки слоя звонка. Модуль звонка грузится после входа, и первый
// `ready` (с `ringing`) и ранние `call.ring` проходят раньше, чем адаптер подпишется на канал.
// Буфер запускается вместе с сессией и отдаёт адаптеру то, что успело прийти.

import type { CallRingPayload } from '@/api/generated/ws'
import { ws } from '@/ws'

const ringing = new Map<string, CallRingPayload>()
let serverOffsetMs = 0

/** Начать запись (открытие сессии). Возвращает остановку, она же очищает буфер. */
export function startRingBuffer(): () => void {
  const offs = [
    ws.onReady((ready) => {
      serverOffsetMs = Date.parse(ready.server_time) - Date.now()
      ringing.clear()
      for (const r of ready.ringing) ringing.set(r.call_id, r)
    }),
    ws.on('call.ring', (r) => {
      ringing.set(r.call_id, r)
    }),
    ws.on('call.ended', (p) => {
      ringing.delete(p.call_id)
    }),
  ]
  return () => {
    for (const off of offs) off()
    ringing.clear()
    serverOffsetMs = 0
  }
}

/**
 * Вызов принят или отклонён этой вкладкой: из буфера его убираем, иначе при новом монтировании
 * слоя (StrictMode, повторный вход) отвеченный вызов вернулся бы карточкой.
 */
export function forgetRinging(callId: string): void {
  ringing.delete(callId)
}

/** Что успело прийти: входящие и смещение часов сервера (server_time − Date.now()), мс. */
export function bufferedRinging(): { ringing: CallRingPayload[]; serverOffsetMs: number } {
  return { ringing: [...ringing.values()], serverOffsetMs }
}
