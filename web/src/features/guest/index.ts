// Гость по ссылке /g/:token: проверка ссылки, вход с именем, гостевая сессия во вкладке,
// соединение `/ws/guest` и контроллер звонка гостя (точка подстановки — controller.ts).

export { createGuestCallController, guestCallSnapshot } from './controller'
export {
  CONNECT_TIMEOUT_MS,
  DEFAULT_RETRY_AFTER_S,
  GuestFlow,
  type GuestCallInput,
  type GuestFlowDeps,
  type GuestWs,
} from './model/guestFlow'
export { createGuestSessionStorage, type GuestSessionStorage } from './model/storage'
export type {
  GuestCallController,
  GuestEntryAlert,
  GuestErrorKind,
  GuestFlowState,
  GuestLinkPreview,
  StoredGuestSession,
} from './model/types'
export { defaultGuestFlowDeps, useGuestFlow } from './model/useGuestFlow'
export {
  GUEST_NAME_MAX,
  guestNameMessage,
  normalizeGuestName,
  validateGuestName,
  type GuestNameError,
} from './model/validation'
