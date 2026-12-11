// Движок звонка WebRTC (mesh до 5 участников, голос + один экран на комнату).
// Памятка — web/src/rtc/README.md. Экраны импортируют только отсюда.

export { createCallEngine } from './engine'
export type {
  CallEngine,
  CallEngineDebug,
  CallEngineDeps,
  CallEngineEvent,
  JoinOptions,
  JoinTarget,
} from './engine'
export { useCallStore } from './store'
export type {
  CallError,
  CallPhase,
  CallStore,
  CallStoreState,
  EndReason,
  Participant,
  PeerConnectionState,
} from './store'
export { SignalingError, signalingErrorCode } from './signaling'
export type {
  CallClientFrame,
  CallServerFrame,
  CallServerPayload,
  CallServerType,
  ReadyInfo,
  SignalingChannel,
} from './signaling'
export type { DeviceOption, MediaDevicesLike, MicStatus } from './media'
export type { Quality } from './speaking'
export type { GetIceServers, IceConfig } from './ice'
