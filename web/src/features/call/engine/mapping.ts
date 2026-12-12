// Сопоставление состояния движка (`@/rtc`) с контрактом экранов (`features/call/model`).
// Таблица — web/src/rtc/README.md, раздел «Сборка CallController Ф9 из движка».

import type { CallEndReason as ServerEndReason, CallChatMessage } from '@/api/generated/ws'
import type { CallStoreState } from '@/rtc'
import type {
  CallChatMessageView,
  CallEndReason,
  CallParticipantView,
  MicStatus,
} from '../model/types'

/** Итоги личного вызова, которые экраны показывают отдельно от «Звонок завершён». */
const INVITE_OUTCOMES: ReadonlySet<string> = new Set(['declined', 'no_answer', 'busy', 'cancelled'])

/** Причина завершения сервера → причина для экранов (`hangup` и прочее — «Звонок завершён»). */
export function serverEndReason(reason: ServerEndReason | null): CallEndReason {
  return reason !== null && INVITE_OUTCOMES.has(reason) ? (reason as CallEndReason) : 'ended'
}

/** Итог звонка движка: при `ended` — итог вызова из `serverEndReason`, если это он. */
export function engineEndReason(
  st: Pick<CallStoreState, 'endReason' | 'serverEndReason'>,
): CallEndReason | null {
  if (st.endReason === null) return null
  if (st.endReason === 'ended') return serverEndReason(st.serverEndReason)
  return st.endReason
}

/** Состояние микрофона движка → MicStatus экранов. */
export function micStatus(st: Pick<CallStoreState, 'mic' | 'phase'>): MicStatus {
  switch (st.mic.status) {
    case 'pending':
      return 'pending'
    case 'live':
      return st.mic.muted ? 'muted' : 'on'
    case 'denied':
      return 'denied'
    case 'missing':
    case 'error':
      return 'missing'
    case 'idle':
      // До запроса микрофона при входе — ждём системный запрос; в звонке — вошёл без микрофона.
      return st.phase === 'preparing' ? 'pending' : 'off'
  }
}

/** Участники движка → плитки экранов (`failed` у соединения — «переподключается»). */
export function participantViews(
  st: Pick<CallStoreState, 'participants' | 'screen'>,
): CallParticipantView[] {
  return st.participants.map((p) => ({
    peerId: p.peerId,
    userId: p.userId,
    name: p.name,
    isGuest: p.isGuest,
    isSelf: p.isSelf,
    muted: p.muted,
    micAvailable: p.micAvailable,
    speaking: p.speaking,
    connection: p.connection === 'failed' ? 'reconnecting' : p.connection,
    sharingScreen: st.screen.sharerPeerId !== null && p.peerId === st.screen.sharerPeerId,
  }))
}

/** Сообщение чата звонка сервера → строка ленты. */
export function chatMessageView(m: CallChatMessage, isSelf: boolean): CallChatMessageView {
  return {
    id: String(m.id),
    kind: m.kind,
    event: m.event,
    peerId: m.peer_id,
    name: m.name,
    isGuest: m.is_guest,
    isSelf,
    text: m.text,
    sentAt: m.sent_at,
    status: 'sent',
  }
}
