import { useState } from 'react'
import { mergeOrder, participantKey } from './selectors'
import type { CallParticipantView } from './types'

function sameOrder(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((key, index) => key === b[index])
}

/**
 * Участники в стабильном порядке: кто был на экране, остаётся на своём месте, даже если
 * движок после переподключения поставил его в конец списка. Ключ — participantKey.
 */
export function useStableParticipants(
  participants: readonly CallParticipantView[],
): CallParticipantView[] {
  const keys = participants.map(participantKey)
  const [order, setOrder] = useState<string[]>(keys)
  const next = mergeOrder(order, keys)
  // Хранение данных прошлого рендера: setState во время рендера своего же компонента
  if (!sameOrder(next, order)) setOrder(next)

  const byKey = new Map(participants.map((p) => [participantKey(p), p]))
  return next.map((key) => byKey.get(key)).filter((p): p is CallParticipantView => !!p)
}
