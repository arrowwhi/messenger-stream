// Синтез звуков уведомлений через Web Audio: без звуковых файлов, только генераторы.

import { runningAudioContext } from './audioContext'

export interface Tone {
  /** Частота, Гц. */
  frequency: number
  /** Начало относительно `at`, с. */
  offset: number
  /** Длительность, с. */
  duration: number
}

/** Громкость сигналов (0..1): заметно, но не резко. */
export const TONE_VOLUME = 0.12
/** Нарастание и затухание огибающей, с: без щелчков на краях. */
const ATTACK = 0.01
const RELEASE = 0.03

/**
 * Запланировать тоны с момента `at` (время контекста). Синусоида с плавной огибающей;
 * после окончания узлы отключаются сами. Возвращает генераторы — их можно остановить.
 */
export function scheduleTones(
  ctx: AudioContext,
  tones: readonly Tone[],
  at = ctx.currentTime,
  volume = TONE_VOLUME,
): OscillatorNode[] {
  return tones.map((tone) => {
    const start = at + tone.offset
    const end = start + tone.duration
    const osc = ctx.createOscillator()
    const gain = ctx.createGain()
    osc.type = 'sine'
    osc.frequency.setValueAtTime(tone.frequency, start)
    gain.gain.setValueAtTime(0, start)
    gain.gain.linearRampToValueAtTime(volume, start + ATTACK)
    gain.gain.setValueAtTime(volume, Math.max(start + ATTACK, end - RELEASE))
    gain.gain.linearRampToValueAtTime(0, end)
    osc.connect(gain)
    gain.connect(ctx.destination)
    osc.onended = () => {
      osc.disconnect()
      gain.disconnect()
    }
    osc.start(start)
    osc.stop(end)
    return osc
  })
}

/** Сигнал нового сообщения: два коротких тона вверх, ~150 мс. */
export const MESSAGE_TONES: readonly Tone[] = [
  { frequency: 880, offset: 0, duration: 0.07 },
  { frequency: 1320, offset: 0.07, duration: 0.08 },
]

/**
 * Сыграть сигнал нового сообщения. Нет Web Audio или контекст не удалось возобновить (не
 * было жеста пользователя) — тихо пропускаем. Ошибок наружу не бросает.
 */
export async function playMessageSound(): Promise<boolean> {
  try {
    const ctx = await runningAudioContext()
    if (!ctx) return false
    scheduleTones(ctx, MESSAGE_TONES)
    return true
  } catch {
    return false
  }
}
