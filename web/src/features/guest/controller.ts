// Точка подстановки контроллера звонка гостя — единственное место, которое заменит Ф11.
//
// Сейчас адаптера движка нет, поэтому гость получает подставной MockCallController со
// снимком из своей сессии: имя, `self.isGuest: true`, `canShareScreen: false`,
// `guestLink: null`, участники из превью ссылки. Подставной код загружается динамически
// и только когда гость действительно входит в звонок (при выключенных звонках маршрута
// /g/:token нет, и этот модуль в сборку не попадает).
//
// Ф11 меняет тело createGuestCallController на настоящий адаптер: сигнальный канал
// поверх уже открытого `/ws/guest` (соединение открывает и закрывает модель гостя),
// `call.join {}` без `chat_id`, ICE — `api.calls.iceServers({ guestToken })`.

import type { CallParticipantView, CallSnapshot } from '@/features/call/model'
import type { GuestCallInput } from './model/guestFlow'
import type { GuestCallController } from './model/types'

/** Контроллер звонка гостя для сессии `input.session`. Вход (`join`) зовёт модель гостя. */
export async function createGuestCallController(
  input: GuestCallInput,
): Promise<GuestCallController> {
  const { MockCallController } = await import('@/features/call/mock')
  return new MockCallController(guestCallSnapshot(input), { animateSpeaking: true })
}

/** Начальный снимок звонка гостя до входа (фаза idle): кто в звонке и своё место. */
export function guestCallSnapshot({ session }: GuestCallInput): CallSnapshot {
  const selfId = session.peer.peer_id
  const others: CallParticipantView[] = session.participants
    .filter((p) => p.peer_id !== selfId)
    .map((p) => ({
      peerId: p.peer_id,
      userId: p.user_id,
      name: p.name,
      isGuest: p.is_guest,
      isSelf: false,
      muted: false,
      micAvailable: true,
      speaking: false,
      connection: 'connected',
      sharingScreen: false,
    }))
  const self: CallParticipantView = {
    peerId: selfId,
    userId: null,
    name: session.peer.name,
    isGuest: true,
    isSelf: true,
    muted: session.peer.muted,
    micAvailable: session.peer.mic_available,
    speaking: false,
    connection: 'connected',
    sharingScreen: false,
  }
  return {
    phase: 'idle',
    endReason: null,
    kind: 'group',
    callId: session.callId,
    chatId: null,
    title: session.chatTitle,
    startedAt: null,
    capacity: 5,
    participants: [...others, self],
    self: { peerId: selfId, isGuest: true, canShareScreen: false },
    mic: {
      status: 'pending',
      devices: [{ id: 'default', label: 'Микрофон по умолчанию' }],
      selectedId: 'default',
      stream: null,
    },
    speaker: { supported: false, devices: [], selectedId: null },
    screen: { sharerPeerId: null, stream: null },
    chat: { messages: [] },
    guestLink: null,
    guestLinkBusy: false,
    audioBlocked: false,
  }
}
