// Общий AudioContext вкладки для звуков уведомлений. Создаётся лениво: на жест
// пользователя (разблокировка автовоспроизведения) или на первый звук. Если браузер держит
// контекст приостановленным (жеста ещё не было), звук тихо пропускается — без ошибок и
// без очереди. Когда контекст впервые оказался в `running`, будим подписчиков
// `onAudioRunning`: только такая вкладка может претендовать на роль ведущей по звуку.

type AudioContextCtor = new () => AudioContext

let context: AudioContext | null = null
const runningListeners = new Set<() => void>()

function audioContextCtor(): AudioContextCtor | null {
  if (typeof window === 'undefined') return null
  const w = window as unknown as {
    AudioContext?: AudioContextCtor
    webkitAudioContext?: AudioContextCtor
  }
  return w.AudioContext ?? w.webkitAudioContext ?? null
}

/** Контекст в `running` — будим ждущих (однократно для каждого). */
function checkRunning() {
  if (!isAudioRunning()) return
  const listeners = [...runningListeners]
  runningListeners.clear()
  for (const listener of listeners) listener()
}

/** Контекст вкладки; `null`, если Web Audio нет или создать не удалось. */
export function getAudioContext(): AudioContext | null {
  if (context && context.state !== 'closed') return context
  const Ctor = audioContextCtor()
  if (!Ctor) return null
  try {
    context = new Ctor()
    context.addEventListener?.('statechange', checkRunning)
  } catch {
    context = null
  }
  checkRunning()
  return context
}

/** Контекст уже создан и в состоянии `running` (без создания и без resume). */
export function isAudioRunning(): boolean {
  return context !== null && context.state === 'running'
}

/**
 * Вызвать `listener`, когда контекст вкладки впервые окажется в `running` (сразу, если
 * уже). Возвращает отписку.
 */
export function onAudioRunning(listener: () => void): () => void {
  if (isAudioRunning()) {
    listener()
    return () => {}
  }
  runningListeners.add(listener)
  return () => runningListeners.delete(listener)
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
  checkRunning()
  return (ctx.state as AudioContextState) === 'running' ? ctx : null
}

const UNLOCK_EVENTS = ['pointerdown', 'pointerup', 'click', 'keydown'] as const

/**
 * Разблокировка автовоспроизведения: на жест (`pointerdown` / `pointerup` / `click` /
 * `keydown`, в фазе перехвата) создаёт контекст и вызывает `resume()`. Слушатели снимаются,
 * только когда контекст действительно перешёл в `running`: браузер может не засчитать
 * первое событие жестом. Возвращает отписку.
 */
export function installAudioUnlock(): () => void {
  if (typeof window === 'undefined') return () => {}
  const options = { capture: true } as const
  let detached = false
  const detach = () => {
    detached = true
    for (const type of UNLOCK_EVENTS) window.removeEventListener(type, unlock, options)
  }
  function unlock() {
    const ctx = getAudioContext()
    if (!ctx) {
      detach() // Web Audio нет — разблокировать нечего.
      return
    }
    if (ctx.state === 'running') {
      detach()
      return
    }
    ctx.resume().then(
      () => {
        checkRunning()
        if (!detached && (ctx.state as AudioContextState) === 'running') detach()
      },
      () => {},
    )
  }
  for (const type of UNLOCK_EVENTS) window.addEventListener(type, unlock, options)
  return detach
}
