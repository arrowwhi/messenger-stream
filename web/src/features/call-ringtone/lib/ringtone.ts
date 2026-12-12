// Синтез рингтона входящего вызова (Web Audio, без файлов): два тона ~1 с, пауза ~2 с,
// по кругу до остановки. Лежит в чанке звонка — основной бандл его не тянет.

import { runningAudioContext, scheduleTones, type Tone } from '@/features/notification-sound'

/** Один рисунок: два тона подряд, ~1 с. */
export const RING_TONES: readonly Tone[] = [
  { frequency: 784, offset: 0, duration: 0.45 },
  { frequency: 988, offset: 0.5, duration: 0.45 },
]
/** Период повтора (рисунок + пауза), мс. */
export const RING_PERIOD_MS = 3_000
/** Громкость рингтона (0..1). */
const RING_VOLUME = 0.1

/**
 * Запустить рингтон; возвращает остановку. Контекст не удалось возобновить (не было жеста
 * пользователя) — молчим, без ошибок и без очереди.
 */
export function startRingtone(): () => void {
  let stopped = false
  let timer: ReturnType<typeof setTimeout> | undefined
  let playing: OscillatorNode[] = []

  runningAudioContext()
    .then((ctx) => {
      if (stopped || !ctx) return
      const cycle = () => {
        if (stopped) return
        playing = scheduleTones(ctx, RING_TONES, ctx.currentTime, RING_VOLUME)
        timer = setTimeout(cycle, RING_PERIOD_MS)
      }
      cycle()
    })
    .catch(() => {})

  return () => {
    stopped = true
    clearTimeout(timer)
    for (const osc of playing) {
      try {
        osc.stop()
      } catch {
        // Уже остановлен.
      }
    }
    playing = []
  }
}
