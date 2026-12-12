// Общий AudioContext вкладки для звуков уведомлений. Создаётся лениво: на первый жест
// пользователя (разблокировка автовоспроизведения) или на первый звук. Если браузер держит
// контекст приостановленным (жеста ещё не было), звук тихо пропускается — без ошибок и
// без очереди.

type AudioContextCtor = new () => AudioContext

let context: AudioContext | null = null

function audioContextCtor(): AudioContextCtor | null {
  if (typeof window === 'undefined') return null
  const w = window as unknown as {
    AudioContext?: AudioContextCtor
    webkitAudioContext?: AudioContextCtor
  }
  return w.AudioContext ?? w.webkitAudioContext ?? null
}

/** Контекст вкладки; `null`, если Web Audio нет или создать не удалось. */
export function getAudioContext(): AudioContext | null {
  if (context && context.state !== 'closed') return context
  const Ctor = audioContextCtor()
  if (!Ctor) return null
  try {
    context = new Ctor()
  } catch {
    context = null
  }
  return context
}

/**
 * Контекст в состоянии `running`, готовый играть. Приостановленный пробуем возобновить;
 * если браузер не дал (не было жеста) — `null`, звук пропускается.
 */
export async function runningAudioContext(): Promise<AudioContext | null> {
  const ctx = getAudioContext()
  if (!ctx) return null
  if (ctx.state === 'running') return ctx
  try {
    await ctx.resume()
  } catch {
    return null
  }
  return (ctx.state as AudioContextState) === 'running' ? ctx : null
}

/**
 * Разблокировка автовоспроизведения: на первый жест (`pointerdown` / `keydown`, в фазе
 * перехвата, однократно) создаёт контекст и вызывает `resume()`. Возвращает отписку.
 */
export function installAudioUnlock(): () => void {
  if (typeof window === 'undefined') return () => {}
  const options = { capture: true } as const
  const detach = () => {
    window.removeEventListener('pointerdown', unlock, options)
    window.removeEventListener('keydown', unlock, options)
  }
  function unlock() {
    detach()
    const ctx = getAudioContext()
    if (ctx && ctx.state !== 'running') ctx.resume().catch(() => {})
  }
  window.addEventListener('pointerdown', unlock, options)
  window.addEventListener('keydown', unlock, options)
  return detach
}
