// Типы гостевого входа в звонок по ссылке /g/:token (DESIGN.md F2–F6, api/PROTOCOL.md §8).

import type { S } from '@/api'
import type { CallController, CallEndReason } from '@/features/call/model'
import type { GuestNameError } from './validation'

export type GuestLinkPreview = S['GuestLinkPreview']
export type GuestSession = S['GuestSession']

/**
 * Гостевая сессия во вкладке: то, что нужно, чтобы после перезагрузки вернуться в тот же
 * звонок без повторного ввода имени. Хранится в sessionStorage по токену ссылки
 * (`GuestSession.guest_token` — «хранить только в памяти вкладки»).
 */
export interface StoredGuestSession {
  /** Секрет гостя: `guest.auth` на `/ws/guest` и `Authorization: Bearer` для ICE. */
  guestToken: string
  callId: string
  /** Своё место в звонке (`peer_id`, имя) — как его выдал сервер. */
  peer: S['CallPeer']
  /** Название группы из превью ссылки. */
  chatTitle: string
  /** Кто был в звонке на момент входа (из превью): подставному контроллеру до адаптера Ф11. */
  participants: S['CallParticipant'][]
}

/** Контроллер звонка гостя. `dispose` — освободить ресурсы, когда звонок закрыт. */
export type GuestCallController = CallController & { dispose?(): void }

/** Почему страница гостя показывает ошибку вместо входа (F3 и соседние состояния). */
export type GuestErrorKind =
  /** 404 `guest_link_invalid`: ссылку отозвали или звонок закончился. */
  | 'invalid'
  /** Мест нет: `count >= capacity` в превью, 409 `room_full` при входе или `call.join`. */
  | 'room_full'
  /** 429: слишком много попыток. */
  | 'rate_limited'
  /** Запрос не дошёл до сервера. */
  | 'network'
  /** Прочие ошибки сервера. */
  | 'failed'
  /** WebSocket закрыт кодом 4409: тот же гость вошёл в другой вкладке. */
  | 'replaced'

/** Ошибка формы входа целиком (не поля имени). */
export type GuestEntryAlert = 'rate_limited' | 'network' | 'failed'

export type GuestFlowState =
  /** Проверяем ссылку (`GET /api/guest/{token}`). */
  | { kind: 'checking' }
  /** Экран входа F2. */
  | {
      kind: 'entry'
      preview: GuestLinkPreview
      /** Имя, с которым показать форму (после «Назад» — введённое раньше). */
      name: string
      submitting: boolean
      nameError: GuestNameError | null
      alert: GuestEntryAlert | null
      /** До какого момента (мс, Date.now()) вход заблокирован после 429; null — нет. */
      retryAt: number | null
    }
  /**
   * Сессия есть, подключаемся к `/ws/guest`. `lost` — связи нет (клиент WebSocket
   * переподключается или браузер офлайн): экран «Нет связи» с «Назад».
   */
  | { kind: 'connecting'; lost: boolean }
  /** В звонке: экраны звонка читают контроллер. */
  | { kind: 'call'; controller: GuestCallController; session: StoredGuestSession }
  /** Звонок закончился или гость вышел (F6). Токен уже удалён. */
  | { kind: 'ended'; reason: CallEndReason | null }
  | { kind: 'error'; error: GuestErrorKind; retryAt: number | null }

export type { CallEndReason }
