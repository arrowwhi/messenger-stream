import { useEffect, useRef } from 'react'
import { useCallSnapshot, useCallUi } from '@/features/call/model'

/** Новый звонок (другой callId) — состояние интерфейса с чистого листа. */
export function useResetUiOnNewCall(): void {
  const callId = useCallSnapshot((s) => s.callId)
  const reset = useCallUi((s) => s.reset)
  const previous = useRef(callId)
  useEffect(() => {
    if (previous.current !== callId && callId !== null) reset()
    previous.current = callId
  }, [callId, reset])
}
