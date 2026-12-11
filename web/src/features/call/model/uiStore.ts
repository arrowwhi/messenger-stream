import { create } from 'zustand'

// Состояние интерфейса звонка (не движка): свёрнут ли звонок, какая панель открыта,
// что из чата звонка уже прочитано, полноэкранный показ экрана. Движку про это знать
// не нужно; при новом звонке состояние сбрасывается (reset).

export type CallPanelTab = 'participants' | 'chat'

export interface CallUiState {
  /** Звонок свёрнут в полосу (E6). */
  collapsed: boolean
  /** Открытая вкладка панели «Участники / Чат звонка»; null — панель закрыта. */
  panel: CallPanelTab | null
  /** Меню устройств (E3). */
  deviceMenuOpen: boolean
  /** Окно гостевой ссылки (F1). */
  guestLinkOpen: boolean
  /** Показ экрана развёрнут на весь экран (Fullscreen API). */
  fullscreen: boolean
  /** Id последнего прочитанного сообщения чата звонка; null — ничего не прочитано. */
  chatSeenId: string | null
  /** Окно «Комната заполнена» (E7) закрыто — до следующего входа не показывать. */
  roomFullDismissed: boolean

  setCollapsed: (collapsed: boolean) => void
  openPanel: (tab: CallPanelTab) => void
  closePanel: () => void
  setDeviceMenuOpen: (open: boolean) => void
  setGuestLinkOpen: (open: boolean) => void
  setFullscreen: (fullscreen: boolean) => void
  markChatSeen: (messageId: string | null) => void
  dismissRoomFull: () => void
  reset: () => void
}

const initial = {
  collapsed: false,
  panel: null,
  deviceMenuOpen: false,
  guestLinkOpen: false,
  fullscreen: false,
  chatSeenId: null,
  roomFullDismissed: false,
} satisfies Partial<CallUiState>

export const useCallUi = create<CallUiState>()((set) => ({
  ...initial,
  setCollapsed: (collapsed) => set({ collapsed }),
  openPanel: (tab) => set({ panel: tab }),
  closePanel: () => set({ panel: null }),
  setDeviceMenuOpen: (deviceMenuOpen) => set({ deviceMenuOpen }),
  setGuestLinkOpen: (guestLinkOpen) => set({ guestLinkOpen }),
  setFullscreen: (fullscreen) => set({ fullscreen }),
  markChatSeen: (chatSeenId) => set({ chatSeenId }),
  dismissRoomFull: () => set({ roomFullDismissed: true }),
  reset: () => set(initial),
}))
