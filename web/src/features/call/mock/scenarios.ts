// Сценарии витрины /__ui/call: готовые снимки звонка и состояние интерфейса для
// каждого кадра из DESIGN.md §3 D–F. Имена — из макетов (§4.4).

import type {
  CallChatMessageView,
  CallParticipantView,
  CallSnapshot,
  IncomingCallView,
} from '../model/types'
import type { CallPanelTab } from '../model/uiStore'
import type { MockCallOptions } from './MockCallController'

export type ScenarioRole = 'member' | 'guest'

/** Где показывать звонок на витрине. */
export type ScenarioSurface =
  | 'stage' // развёрнутый звонок
  | 'chat' // макет чата (вход в звонок, свёрнутый звонок, итог, входящий вызов)

export interface CallScenario {
  id: string
  group: string
  label: string
  role: ScenarioRole
  surface: ScenarioSurface
  create: () => CallSnapshot
  options?: MockCallOptions
  ui?: {
    collapsed?: boolean
    panel?: CallPanelTab | null
    deviceMenuOpen?: boolean
    guestLinkOpen?: boolean
    /** Сообщения чата уже прочитаны (иначе все чужие — непрочитанные). */
    chatSeen?: boolean
  }
  incoming?: IncomingCallView
  /** Показать поддельный поток экрана у этого участника (по имени). */
  screenFrom?: string
  /** Что сделать сразу после запуска (например, событие для тоста). */
  start?: 'mic_device_lost' | 'peer_lost'
}

// --- Люди ---

interface Person {
  userId: number | null
  peerId: string
  name: string
}

const DIMA: Person = { userId: 4, peerId: 'peer-dima', name: 'Дима Орлов' }
const ANNA: Person = { userId: 1, peerId: 'peer-anna', name: 'Анна Смирнова' }
const OLEG: Person = { userId: 2, peerId: 'peer-oleg', name: 'Олег Ким' }
const MASHA: Person = { userId: 3, peerId: 'peer-masha', name: 'Маша Петрова' }
const IGOR: Person = { userId: 6, peerId: 'peer-igor', name: 'Игорь Соколов' }
const KATYA: Person = { userId: null, peerId: 'peer-katya', name: 'Катя' }

const GROUP_TITLE = 'Поход на выходных'
const GROUP_CHAT_ID = 20

function minutesAgo(minutes: number, seconds = 0): string {
  return new Date(Date.now() - (minutes * 60 + seconds) * 1000).toISOString()
}

function participant(
  person: Person,
  self: Person,
  patch: Partial<CallParticipantView> = {},
): CallParticipantView {
  return {
    peerId: person.peerId,
    userId: person.userId,
    name: person.name,
    isGuest: person.userId === null,
    isSelf: person.peerId === self.peerId,
    muted: false,
    micAvailable: true,
    speaking: false,
    connection: 'connected',
    sharingScreen: false,
    ...patch,
  }
}

const MICS = [
  { id: 'mic-builtin', label: 'Встроенный микрофон' },
  { id: 'mic-airpods', label: 'AirPods Pro' },
  { id: 'mic-yeti', label: 'USB-микрофон Blue Yeti' },
]
const SPEAKERS = [
  { id: 'spk-builtin', label: 'Встроенные динамики' },
  { id: 'spk-airpods', label: 'AirPods Pro' },
]

interface BaseInput {
  self?: Person
  people?: Person[]
  patch?: Partial<Record<string, Partial<CallParticipantView>>>
}

/** Активный групповой звонок; people — все участники, включая себя, в порядке входа. */
function groupCall({ self = DIMA, people = [DIMA, ANNA, OLEG], patch = {} }: BaseInput = {}) {
  return (): CallSnapshot => ({
    phase: 'active',
    endReason: null,
    kind: 'group',
    callId: 'call-hike',
    chatId: GROUP_CHAT_ID,
    title: GROUP_TITLE,
    startedAt: minutesAgo(12, 47),
    capacity: 5,
    participants: people.map((p) => participant(p, self, patch[p.peerId])),
    self: {
      peerId: self.peerId,
      isGuest: self.userId === null,
      canShareScreen: self.userId !== null,
    },
    mic: { status: 'on', devices: MICS, selectedId: 'mic-builtin', stream: null },
    speaker: { supported: true, devices: SPEAKERS, selectedId: 'spk-airpods' },
    screen: { sharerPeerId: null, stream: null },
    chat: { messages: [] },
    guestLink: null,
    guestLinkBusy: false,
    audioBlocked: false,
  })
}

function withPatch(
  create: () => CallSnapshot,
  patch: (s: CallSnapshot) => Partial<CallSnapshot>,
): () => CallSnapshot {
  return () => {
    const s = create()
    return { ...s, ...patch(s) }
  }
}

function sharing(create: () => CallSnapshot, sharer: Person): () => CallSnapshot {
  return withPatch(create, (s) => ({
    screen: { sharerPeerId: sharer.peerId, stream: null },
    participants: s.participants.map((p) =>
      p.peerId === sharer.peerId ? { ...p, sharingScreen: true } : p,
    ),
  }))
}

function message(
  author: Person,
  self: Person,
  minutes: number,
  text: string,
  status: CallChatMessageView['status'] = 'sent',
): CallChatMessageView {
  return {
    id: `m-${author.peerId}-${minutes}`,
    kind: 'text',
    event: null,
    peerId: author.peerId,
    name: author.name,
    isGuest: author.userId === null,
    isSelf: author.peerId === self.peerId,
    text,
    sentAt: minutesAgo(minutes),
    status,
  }
}

function joined(guest: Person, minutes: number): CallChatMessageView {
  return {
    id: `sys-${guest.peerId}-${minutes}`,
    kind: 'system',
    event: 'joined',
    peerId: guest.peerId,
    name: guest.name,
    isGuest: true,
    isSelf: false,
    text: null,
    sentAt: minutesAgo(minutes),
    status: 'sent',
  }
}

function chatMessages(self: Person): CallChatMessageView[] {
  return [
    joined(KATYA, 6),
    message(KATYA, self, 5, 'Всем привет! Меня слышно?'),
    message(OLEG, self, 5, 'Катя, слышно отлично'),
    message(ANNA, self, 4, 'Скинь, пожалуйста, ссылку на маршрут в общий чат'),
  ]
}

const WITH_GUEST = [DIMA, ANNA, OLEG, KATYA]

const preparing = (status: CallSnapshot['mic']['status']) =>
  withPatch(groupCall(), (s) => ({
    phase: 'preparing',
    startedAt: null,
    participants: [],
    mic: { ...s.mic, status, devices: status === 'missing' ? [] : s.mic.devices },
  }))

const ended = (reason: CallSnapshot['endReason'], self: Person = DIMA) =>
  withPatch(groupCall({ self, people: self === KATYA ? WITH_GUEST : undefined }), () => ({
    phase: 'ended',
    endReason: reason,
  }))

const directCall = withPatch(groupCall({ people: [DIMA, OLEG] }), () => ({
  kind: 'direct',
  callId: 'call-oleg',
  chatId: 10,
  title: OLEG.name,
  startedAt: minutesAgo(4, 7),
}))

const incomingFromOleg: IncomingCallView = {
  callId: 'call-incoming-oleg',
  chatId: 10,
  from: { userId: OLEG.userId!, name: OLEG.name },
  expiresAt: new Date(Date.now() + 30_000).toISOString(),
}

const idle = withPatch(groupCall(), () => ({
  phase: 'idle',
  kind: null,
  callId: null,
  chatId: null,
  title: null,
  startedAt: null,
  participants: [],
}))

export const SCENARIOS: CallScenario[] = [
  // Вход (E8)
  {
    id: 'prepare-pending',
    group: 'Вход',
    label: 'Ожидание разрешения',
    role: 'member',
    surface: 'chat',
    create: preparing('pending'),
  },
  {
    id: 'prepare-denied',
    group: 'Вход',
    label: 'Отказ в доступе',
    role: 'member',
    surface: 'chat',
    create: preparing('denied'),
    options: { micOutcome: 'deny' },
  },
  {
    id: 'prepare-missing',
    group: 'Вход',
    label: 'Микрофон не найден',
    role: 'member',
    surface: 'chat',
    create: preparing('missing'),
    options: { micOutcome: 'missing' },
  },
  {
    id: 'no-mic',
    group: 'Вход',
    label: 'В звонке без микрофона',
    role: 'member',
    surface: 'stage',
    create: withPatch(
      groupCall({ patch: { 'peer-dima': { muted: true, micAvailable: false } } }),
      (s) => ({ mic: { ...s.mic, status: 'off' } }),
    ),
    options: { micOutcome: 'grant' },
  },
  // Звонок (E2, D3)
  {
    id: 'call-1',
    group: 'Звонок',
    label: 'Вы один',
    role: 'member',
    surface: 'stage',
    create: groupCall({ people: [DIMA] }),
  },
  {
    id: 'call-2',
    group: 'Звонок',
    label: '2 участника',
    role: 'member',
    surface: 'stage',
    create: groupCall({ people: [DIMA, ANNA] }),
  },
  {
    id: 'call-3',
    group: 'Звонок',
    label: '3 участника: говорит, микрофон выкл.',
    role: 'member',
    surface: 'stage',
    create: groupCall({
      patch: { 'peer-anna': { speaking: true }, 'peer-oleg': { muted: true } },
    }),
  },
  {
    id: 'call-4',
    group: 'Звонок',
    label: '4 участника',
    role: 'member',
    surface: 'stage',
    create: groupCall({ people: [DIMA, ANNA, OLEG, MASHA] }),
  },
  {
    id: 'call-5',
    group: 'Звонок',
    label: '5 участников',
    role: 'member',
    surface: 'stage',
    create: groupCall({
      people: [DIMA, ANNA, OLEG, MASHA, IGOR],
      patch: { 'peer-masha': { speaking: true }, 'peer-oleg': { muted: true } },
    }),
  },
  {
    id: 'speaking',
    group: 'Звонок',
    label: 'Говорят по очереди (анимация)',
    role: 'member',
    surface: 'stage',
    create: groupCall({ people: [DIMA, ANNA, OLEG, MASHA] }),
    options: { animateSpeaking: true },
  },
  {
    id: 'self-muted',
    group: 'Звонок',
    label: 'Свой микрофон выключен',
    role: 'member',
    surface: 'stage',
    create: withPatch(groupCall({ patch: { 'peer-dima': { muted: true } } }), (s) => ({
      mic: { ...s.mic, status: 'muted' },
    })),
  },
  {
    id: 'other-muted',
    group: 'Звонок',
    label: 'Микрофон выключен у другого',
    role: 'member',
    surface: 'stage',
    create: groupCall({ patch: { 'peer-oleg': { muted: true } } }),
  },
  {
    id: 'peer-reconnecting',
    group: 'Звонок',
    label: 'Участник переподключается',
    role: 'member',
    surface: 'stage',
    create: groupCall({
      people: [DIMA, ANNA, OLEG, IGOR],
      patch: {
        'peer-igor': { connection: 'reconnecting' },
        'peer-oleg': { connection: 'connecting' },
      },
    }),
  },
  {
    id: 'peer-lost',
    group: 'Звонок',
    label: 'Обрыв участника → тост',
    role: 'member',
    surface: 'stage',
    create: groupCall({ people: [DIMA, ANNA, OLEG, IGOR] }),
    start: 'peer_lost',
  },
  {
    id: 'own-drop',
    group: 'Звонок',
    label: 'Свой обрыв',
    role: 'member',
    surface: 'stage',
    create: withPatch(groupCall(), () => ({ phase: 'reconnecting' })),
  },
  {
    id: 'own-failed',
    group: 'Звонок',
    label: 'Не удалось переподключиться',
    role: 'member',
    surface: 'stage',
    create: withPatch(groupCall(), () => ({ phase: 'failed' })),
  },
  {
    id: 'audio-blocked',
    group: 'Звонок',
    label: 'Звук заблокирован браузером',
    role: 'member',
    surface: 'stage',
    create: withPatch(groupCall(), () => ({ audioBlocked: true })),
  },
  {
    id: 'direct',
    group: 'Звонок',
    label: 'Личный звонок',
    role: 'member',
    surface: 'stage',
    create: directCall,
  },
  {
    id: 'direct-muted',
    group: 'Звонок',
    label: 'Личный: собеседник выключил микрофон',
    role: 'member',
    surface: 'stage',
    create: withPatch(directCall, (s) => ({
      participants: s.participants.map((p) => (p.isSelf ? p : { ...p, muted: true })),
    })),
  },
  // Показ экрана (E4, E5)
  {
    id: 'screen-viewer',
    group: 'Показ экрана',
    label: 'Зритель',
    role: 'member',
    surface: 'stage',
    create: sharing(groupCall({ people: [DIMA, ANNA, OLEG, MASHA] }), OLEG),
    screenFrom: OLEG.name,
  },
  {
    id: 'screen-viewer-placeholder',
    group: 'Показ экрана',
    label: 'Зритель: картинка ещё не пришла',
    role: 'member',
    surface: 'stage',
    create: sharing(groupCall({ people: [DIMA, ANNA, OLEG, MASHA] }), OLEG),
  },
  {
    id: 'screen-self',
    group: 'Показ экрана',
    label: 'Я показываю',
    role: 'member',
    surface: 'stage',
    create: sharing(groupCall({ people: [DIMA, ANNA, OLEG, MASHA] }), DIMA),
  },
  {
    id: 'screen-busy',
    group: 'Показ экрана',
    label: 'Занят другим: 5 участников',
    role: 'member',
    surface: 'stage',
    create: sharing(
      groupCall({
        people: [DIMA, ANNA, OLEG, MASHA, IGOR],
        patch: { 'peer-anna': { speaking: true } },
      }),
      OLEG,
    ),
    screenFrom: OLEG.name,
  },
  // Устройства (E3)
  {
    id: 'devices',
    group: 'Устройства',
    label: 'Список микрофонов и динамиков',
    role: 'member',
    surface: 'stage',
    create: groupCall(),
    ui: { deviceMenuOpen: true },
  },
  {
    id: 'devices-no-speaker',
    group: 'Устройства',
    label: 'Динамик выбрать нельзя',
    role: 'member',
    surface: 'stage',
    create: withPatch(groupCall(), () => ({
      speaker: { supported: false, devices: [], selectedId: null },
    })),
    ui: { deviceMenuOpen: true },
  },
  {
    id: 'devices-lost',
    group: 'Устройства',
    label: 'Микрофон отключился',
    role: 'member',
    surface: 'stage',
    create: groupCall(),
    start: 'mic_device_lost',
  },
  // Гость и чат звонка (F4, F5)
  {
    id: 'guest-chat-empty',
    group: 'Гость в звонке',
    label: 'Чат звонка пуст',
    role: 'member',
    surface: 'stage',
    create: groupCall({ people: WITH_GUEST }),
    ui: { panel: 'chat' },
  },
  {
    id: 'guest-chat-messages',
    group: 'Гость в звонке',
    label: 'Чат с сообщениями',
    role: 'member',
    surface: 'stage',
    create: withPatch(groupCall({ people: WITH_GUEST }), () => ({
      chat: {
        messages: [
          ...chatMessages(DIMA),
          message(DIMA, DIMA, 1, 'Тогда до субботы!', 'sending'),
          message(DIMA, DIMA, 0, 'Проверю, дошло ли', 'failed'),
        ],
      },
    })),
    ui: { panel: 'chat', chatSeen: true },
  },
  {
    id: 'guest-chat-unread',
    group: 'Гость в звонке',
    label: 'Непрочитанные (панель закрыта)',
    role: 'member',
    surface: 'stage',
    create: withPatch(groupCall({ people: WITH_GUEST }), () => ({
      chat: { messages: chatMessages(DIMA) },
    })),
  },
  {
    id: 'participants-panel',
    group: 'Гость в звонке',
    label: 'Панель «Участники»',
    role: 'member',
    surface: 'stage',
    create: groupCall({
      people: WITH_GUEST,
      patch: { 'peer-anna': { speaking: true }, 'peer-oleg': { muted: true } },
    }),
    ui: { panel: 'participants' },
  },
  {
    id: 'guest-view',
    group: 'Вид гостя',
    label: 'Гость: разговор и чат',
    role: 'guest',
    surface: 'stage',
    create: withPatch(
      groupCall({ self: KATYA, people: WITH_GUEST, patch: { 'peer-anna': { speaking: true } } }),
      () => ({ chat: { messages: chatMessages(KATYA) } }),
    ),
    ui: { panel: 'chat', chatSeen: true },
  },
  {
    id: 'guest-view-screen',
    group: 'Вид гостя',
    label: 'Гость: кто-то показывает экран',
    role: 'guest',
    surface: 'stage',
    create: sharing(groupCall({ self: KATYA, people: WITH_GUEST }), OLEG),
    screenFrom: OLEG.name,
  },
  {
    id: 'guest-view-reconnecting',
    group: 'Вид гостя',
    label: 'Гость: переподключение',
    role: 'guest',
    surface: 'stage',
    create: withPatch(groupCall({ self: KATYA, people: WITH_GUEST }), () => ({
      phase: 'reconnecting',
    })),
  },
  {
    id: 'guest-ended',
    group: 'Вид гостя',
    label: 'Гость: звонок завершён (F6)',
    role: 'guest',
    surface: 'stage',
    create: ended('ended', KATYA),
  },
  // Гостевая ссылка (F1)
  {
    id: 'link-none',
    group: 'Гостевая ссылка',
    label: 'Ссылки нет',
    role: 'member',
    surface: 'stage',
    create: groupCall(),
    ui: { guestLinkOpen: true },
  },
  {
    id: 'link-created',
    group: 'Гостевая ссылка',
    label: 'Ссылка создана',
    role: 'member',
    surface: 'stage',
    create: withPatch(groupCall(), () => ({
      guestLink: { url: `${location.origin}/g/k2v9-xq7p-m3t8-hike` },
    })),
    ui: { guestLinkOpen: true },
  },
  // Итоги (E7, E10, F6)
  {
    id: 'room-full',
    group: 'Итоги',
    label: 'Комната заполнена',
    role: 'member',
    surface: 'chat',
    create: ended('room_full'),
  },
  {
    id: 'ended',
    group: 'Итоги',
    label: 'Звонок завершён',
    role: 'member',
    surface: 'stage',
    create: ended('ended'),
  },
  {
    id: 'left',
    group: 'Итоги',
    label: 'Вы вышли из звонка',
    role: 'member',
    surface: 'stage',
    create: ended('left'),
  },
  {
    id: 'replaced',
    group: 'Итоги',
    label: 'Продолжается на другом устройстве',
    role: 'member',
    surface: 'stage',
    create: ended('replaced'),
  },
  // Свёрнутый звонок (E6)
  {
    id: 'collapsed',
    group: 'Свёрнутый',
    label: 'Обычный',
    role: 'member',
    surface: 'chat',
    create: groupCall({ patch: { 'peer-anna': { speaking: true } } }),
    ui: { collapsed: true },
    options: { animateSpeaking: true },
  },
  {
    id: 'collapsed-screen',
    group: 'Свёрнутый',
    label: 'Идёт показ экрана',
    role: 'member',
    surface: 'chat',
    create: sharing(groupCall(), OLEG),
    ui: { collapsed: true },
  },
  {
    id: 'collapsed-reconnecting',
    group: 'Свёрнутый',
    label: 'Переподключение',
    role: 'member',
    surface: 'chat',
    create: withPatch(groupCall(), () => ({ phase: 'reconnecting' })),
    ui: { collapsed: true },
  },
  // Входящий вызов (D2)
  {
    id: 'incoming',
    group: 'Входящий',
    label: 'Входящий вызов',
    role: 'member',
    surface: 'chat',
    create: idle,
    incoming: incomingFromOleg,
  },
  {
    id: 'incoming-in-call',
    group: 'Входящий',
    label: 'Вы уже в звонке',
    role: 'member',
    surface: 'chat',
    create: groupCall({ people: [DIMA, ANNA, MASHA] }),
    ui: { collapsed: true },
    incoming: incomingFromOleg,
  },
]

export const DEFAULT_SCENARIO_ID = 'call-3'
