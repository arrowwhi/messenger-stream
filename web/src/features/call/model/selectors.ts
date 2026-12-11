// Производные для экранов звонка — чистые функции, без React.

import type { CallChatMessageView, CallParticipantView, CallPhase, CallSnapshot } from './types'

/**
 * Ключ плитки и стабильного порядка: userId, а у гостя peerId. При переподключении
 * peerId меняется, а userId — нет, поэтому плитка не перемонтируется.
 */
export function participantKey(p: Pick<CallParticipantView, 'userId' | 'peerId'>): string {
  return p.userId !== null ? `u${p.userId}` : `p${p.peerId}`
}

/**
 * Новый порядок ключей: прежние остаются на своих местах, ушедшие выпадают,
 * новые добавляются в конец в порядке снимка.
 */
export function mergeOrder(previous: readonly string[], keys: readonly string[]): string[] {
  const present = new Set(keys)
  const kept = previous.filter((key) => present.has(key))
  const known = new Set(kept)
  return [...kept, ...keys.filter((key) => !known.has(key))]
}

/** Вкладка «Чат звонка» видна, только когда в звонке есть гость (PROTOCOL.md §9). */
export function hasGuest(participants: readonly CallParticipantView[]): boolean {
  return participants.some((p) => p.isGuest)
}

/** Чат звонка доступен: групповой звонок и среди участников есть гость. */
export function isChatAvailable(snapshot: Pick<CallSnapshot, 'kind' | 'participants'>): boolean {
  return snapshot.kind !== 'direct' && hasGuest(snapshot.participants)
}

/**
 * Отметка «прочитано до»: id последнего чужого текстового сообщения. Свои сообщения
 * в отметку не попадают — у неподтверждённого id меняется (client_id → серверный),
 * и отметка потерялась бы. Чужие сообщения приходят уже с серверным id.
 */
export function chatSeenMarker(messages: readonly CallChatMessageView[]): string | null {
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i]!
    if (m.kind === 'text' && !m.isSelf) return m.id
  }
  return null
}

/**
 * Непрочитанные сообщения чата звонка: чужие текстовые после отметки chatSeenMarker.
 * Свои никогда не непрочитанные. Отметка выпала из окна последних сообщений (окно
 * отбрасывает старые) или не задана — все оставшиеся чужие новее неё.
 */
export function countUnread(
  messages: readonly CallChatMessageView[],
  seenId: string | null,
): number {
  const seenIndex = seenId === null ? -1 : messages.findIndex((m) => m.id === seenId)
  return messages.slice(seenIndex + 1).filter((m) => m.kind === 'text' && !m.isSelf).length
}

/** Фазы, в которых показывается экран звонка (а не вход, итог или ничего). */
export function isStagePhase(phase: CallPhase): boolean {
  return phase === 'joining' || phase === 'active' || phase === 'reconnecting' || phase === 'failed'
}

/** Длительность от startedAt: «4:07», «12:47», «1:02:03». */
export function formatElapsed(startedAt: string | null, now: number): string {
  if (!startedAt) return '0:00'
  const total = Math.max(0, Math.floor((now - Date.parse(startedAt)) / 1000))
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = String(total % 60).padStart(2, '0')
  return hours > 0
    ? `${hours}:${String(minutes).padStart(2, '0')}:${seconds}`
    : `${minutes}:${seconds}`
}

/** Короткое имя для тостов и подсказок: первое слово («Олег Ким» → «Олег»), без склонения. */
export function firstName(name: string): string {
  return name.trim().split(/\s+/)[0] ?? name
}
