// Модель звонка для экранов: интерфейс контроллера, провайдер, хуки, состояние интерфейса.
export type * from './types'
export { CallProvider, type CallProviderProps } from './CallProvider'
export {
  useCallActions,
  useCallController,
  useCallEvents,
  useCallSnapshot,
  useIncomingCall,
  useIncomingCallActions,
} from './hooks'
export { useCallUi, type CallPanelTab, type CallUiState } from './uiStore'
export {
  chatSeenMarker,
  countUnread,
  firstName,
  formatElapsed,
  hasGuest,
  isChatAvailable,
  isStagePhase,
  mergeOrder,
  participantKey,
} from './selectors'
export { chooseGridLayout, type GridLayout, type TileAvatarSize } from './layout'
export { useStableParticipants } from './useStableParticipants'
export { useElapsed } from './useElapsed'
