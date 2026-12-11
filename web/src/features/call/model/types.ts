// Интерфейс «состояние и действия звонка», от которого зависят экраны (Ф9).
// Согласован с движком (Ф8): экраны читают снимок CallSnapshot и зовут действия
// CallActions; RTCPeerConnection, SDP и кадров WS здесь нет. Адаптер
// «хранилище движка → CallController» пишет Ф11 и подставляет через CallProvider.
// Имена не менять: по ним пишется адаптер.
//
// Состояние интерфейса (свёрнут ли звонок, открыта ли панель, непрочитанные чата
// звонка, полноэкранный режим) — не здесь, а в uiStore.ts.

export type CallPhase =
  | 'idle' // звонка нет
  | 'preparing' // запрос микрофона / экраны E8 до входа
  | 'joining' // call.join отправлен, ждём call.state
  | 'ringing' // личный исходящий вызов (D1)
  | 'active'
  | 'reconnecting' // свой обрыв (E9 «Соединение потеряно. Переподключаемся…»)
  | 'failed' // не удалось переподключиться (E9) — есть retry()/leave()
  | 'ended' // см. endReason

export type CallEndReason =
  | 'left' // вышел сам
  | 'ended' // звонок завершён (вышел последний / hangup)
  | 'room_full' // E7
  | 'replaced' // «Звонок продолжается на другом устройстве»
  | 'declined'
  | 'no_answer'
  | 'busy'
  | 'cancelled' // итоги личного вызова (D1)
  | 'kicked' // удалён из группы
  | 'error'

export type MicStatus =
  | 'pending' // висит системный запрос разрешения
  | 'on'
  | 'muted'
  | 'denied' // отказ в разрешении
  | 'missing' // устройства нет (и «устройство занято» — адаптер сводит сюда)
  | 'off' // вошёл «без микрофона» (только слушать)

export type PeerConnection = 'connecting' | 'connected' | 'reconnecting'

export interface CallParticipantView {
  peerId: string
  userId: number | null // у гостя null
  name: string
  isGuest: boolean
  isSelf: boolean
  muted: boolean
  micAvailable: boolean // false — вошёл без микрофона
  speaking: boolean
  connection: PeerConnection // для себя всегда 'connected'
  sharingScreen: boolean
}

export interface MediaDeviceOption {
  id: string
  label: string
}

export interface CallChatMessageView {
  id: string // серверный id или client_id для неподтверждённых
  kind: 'text' | 'system'
  event: 'joined' | 'left' | null
  peerId: string
  name: string
  isGuest: boolean
  isSelf: boolean
  text: string | null
  sentAt: string // ISO
  status: 'sent' | 'sending' | 'failed'
}

export interface CallSnapshot {
  phase: CallPhase
  endReason: CallEndReason | null
  kind: 'direct' | 'group' | null
  callId: string | null
  chatId: number | null
  title: string | null // название группы / имя собеседника
  startedAt: string | null // ISO, от него таймер
  capacity: number // 5
  participants: CallParticipantView[] // включая себя; стабильный порядок и ключ плитки держит UI (userId ?? peerId)
  // canShareScreen=false: гость, мобильный браузер без getDisplayMedia
  self: { peerId: string | null; isGuest: boolean; canShareScreen: boolean }
  mic: {
    status: MicStatus
    devices: MediaDeviceOption[]
    selectedId: string | null
    stream: MediaStream | null
  }
  speaker: { supported: boolean; devices: MediaDeviceOption[]; selectedId: string | null }
  // stream=null у показывающего и пока дорожка не пришла
  screen: { sharerPeerId: string | null; stream: MediaStream | null }
  // «Вкладка видна» UI считает сам: есть ли гость среди participants
  chat: { messages: CallChatMessageView[] }
  guestLink: { url: string } | null // у гостя и в личном звонке всегда null
  guestLinkBusy: boolean
  // Браузер не дал воспроизвести звук без жеста пользователя — кнопка «Включить звук»
  audioBlocked: boolean
}

// join, startScreenShare, resumeAudio и retryMicPermission экраны вызывают синхронно
// из обработчика нажатия (без await и таймеров до вызова) — иначе Safari откажет.
export interface CallActions {
  join(target: { chatId: number } | { guest: true }, opts?: { withoutMic?: boolean }): void
  leave(): void
  retry(): void // из phase 'failed'
  toggleMic(): void
  // E8 «Проверить ещё раз»; в звонке — нажатие на микрофон при mic.status off/denied/missing
  retryMicPermission(): void
  selectMic(deviceId: string): void
  selectSpeaker(deviceId: string): void
  startScreenShare(): void
  stopScreenShare(): void
  sendChatMessage(text: string): void
  createGuestLink(): void
  revokeGuestLink(): void
  resumeAudio(): void
  // личный вызов
  invite(chatId: number): void
  cancelInvite(): void
}

export interface CallEvent {
  // разовые события для тостов
  type:
    | 'peer_joined'
    | 'peer_left'
    | 'peer_lost'
    | 'mic_device_lost'
    | 'screen_busy'
    | 'guest_link_revoked'
    | 'error'
  peerName?: string
  message?: string
}

export interface CallController {
  getSnapshot(): CallSnapshot // стабильная ссылка, пока ничего не менялось
  subscribe(listener: () => void): () => void // совместимо с useSyncExternalStore и zustand
  onEvent(listener: (e: CallEvent) => void): () => void
  actions: CallActions
}

// Входящий вызов (D2) — отдельно от звонка, потому что возможен поверх активного.
export interface IncomingCallView {
  callId: string
  chatId: number
  from: { userId: number; name: string }
  expiresAt: string
}

export interface IncomingCallController {
  getSnapshot(): IncomingCallView | null
  subscribe(listener: () => void): () => void
  accept(callId: string): void
  decline(callId: string): void
}

export type CallJoinTarget = Parameters<CallActions['join']>[0]
