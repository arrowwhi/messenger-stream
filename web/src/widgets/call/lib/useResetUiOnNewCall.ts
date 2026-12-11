import { useEffect, useRef } from 'react'
import { useCallSnapshot, useCallUi, type CallPhase } from '@/features/call/model'

const OUTSIDE: ReadonlySet<CallPhase> = new Set(['idle', 'ended'])
const ENTERING: ReadonlySet<CallPhase> = new Set(['preparing', 'ringing', 'joining'])

/**
 * Новый звонок — состояние интерфейса (свёрнут, панели, прочитанное) с чистого листа.
 * Новый звонок — это вход (фаза из idle/ended в preparing/ringing/joining; ringing — исходящий личный вызов,
 * callId может прийти позже): callId принадлежит
 * комнате и при повторном входе в тот же чат не меняется. Смена callId — тоже сброс.
 */
export function useResetUiOnNewCall(): void {
  const callId = useCallSnapshot((s) => s.callId)
  const phase = useCallSnapshot((s) => s.phase)
  const reset = useCallUi((s) => s.reset)
  const previous = useRef({ callId, phase })
  useEffect(() => {
    const was = previous.current
    previous.current = { callId, phase }
    const otherRoom = was.callId !== callId && callId !== null
    const entering = OUTSIDE.has(was.phase) && ENTERING.has(phase)
    if (otherRoom || entering) reset()
  }, [callId, phase, reset])
}
