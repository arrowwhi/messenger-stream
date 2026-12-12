// Адаптер движка звонка для экранов (Ф11): CallController и IncomingCallController поверх
// `@/rtc` и канала `call.*`. Грузится только слоем звонка (app/call) — отдельным чанком.
export {
  createCallController,
  type CallControllerChannel,
  type CallControllerDeps,
  type CallControllerHandle,
  type ChatInfo,
  type GuestLinkApi,
} from './createCallController'
export { gateSignaling, type SignalingGate } from './signalingGate'
