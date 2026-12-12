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

/** Затухание при досрочной остановке, с. */
export const FADE_OUT = 0.04
/** Сигнал сообщения — не чаще раза в столько миллисекунд на вкладку. */
export const MESSAGE_SOUND_MIN_INTERVAL_MS = 1_500

/** Запланированный тон: генератор и его огибающая. */
export interface ScheduledTone {
  osc: OscillatorNode
  gain: GainNode
}

/**
 * Запланировать тоны с момента `at` (время контекста). Синусоида с плавной огибающей;
 * после окончания узлы отключаются сами. Возвращает узлы — их можно погасить `fadeOut`.
 */
export function scheduleTones(
  ctx: AudioContext,
  tones: readonly Tone[],
  at = ctx.currentTime,
  volume = TONE_VOLUME,
): ScheduledTone[] {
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
    return { osc, gain }
  })
}

/** Досрочно погасить тоны: короткое затухание вместо щелчка от резкой остановки. */
export function fadeOut(ctx: AudioContext, tones: readonly ScheduledTone[]): void {
  const now = ctx.currentTime
  for (const { osc, gain } of tones) {
    try {
      gain.gain.cancelScheduledValues(now)
      gain.gain.setValueAtTime(gain.gain.value, now)
      gain.gain.linearRampToValueAtTime(0, now + FADE_OUT)
      osc.stop(now + FADE_OUT)
    } catch {
      // Уже остановлен.
    }
  }
}

/** Сигнал нового сообщения: два коротких тона вверх, ~150 мс. */
export const MESSAGE_TONES: readonly Tone[] = [
  { frequency: 880, offset: 0, duration: 0.07 },
  { frequency: 1320, offset: 0.07, duration: 0.08 },
]

let lastMessageSoundAt = -Infinity

/**
 * Сыграть сигнал нового сообщения — не чаще раза в 1,5 с на вкладку (пачка сообщений даёт
 * один сигнал). Нет Web Audio или контекст не удалось возобновить (не было жеста
 * пользователя) — тихо пропускаем. Ошибок наружу не бросает.
 */
export async function playMessageSound(): Promise<boolean> {
  if (Date.now() - lastMessageSoundAt < MESSAGE_SOUND_MIN_INTERVAL_MS) return false
  try {
    const ctx = await runningAudioContext()
    if (!ctx) return false
    if (Date.now() - lastMessageSoundAt < MESSAGE_SOUND_MIN_INTERVAL_MS) return false
    lastMessageSoundAt = Date.now()
    scheduleTones(ctx, MESSAGE_TONES)
    return true
  } catch {
    return false
  }
}

/** Один короткий сигнал (тот же, что у сообщения) без ограничения частоты. */
export async function playShortSignal(): Promise<boolean> {
  try {
    const ctx = await runningAudioContext()
    if (!ctx) return false
    scheduleTones(ctx, MESSAGE_TONES)
    return true
  } catch {
    return false
  }
}
