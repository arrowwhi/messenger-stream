// Имя гостя: 1–32 символа после обрезки пробелов (CreateGuestSessionRequest.name).

import type { S } from '@/api'

export const GUEST_NAME_MAX = 32

/** Код ошибки поля имени: коды контракта (422 `fields.name`) и клиентские. */
export type GuestNameError = S['FieldErrorCode']

/** Имя, которое уйдёт на сервер: без крайних пробелов. */
export function normalizeGuestName(raw: string): string {
  return raw.trim()
}

/** Длина в символах Unicode (эмодзи — один символ, как считает сервер). */
function length(s: string): number {
  return [...s].length
}

/** Ошибка имени или null, если имя подходит. Принимает уже нормализованное имя. */
export function validateGuestName(name: string): GuestNameError | null {
  if (name === '') return 'required'
  if (length(name) > GUEST_NAME_MAX) return 'too_long'
  return null
}

const NAME_TEXTS: Partial<Record<GuestNameError, string>> = {
  required: 'Введите имя',
  too_short: 'Введите имя',
  too_long: `Не длиннее ${GUEST_NAME_MAX} символов`,
}

/** Текст ошибки поля «Ваше имя». */
export function guestNameMessage(code: GuestNameError): string {
  return NAME_TEXTS[code] ?? 'Недопустимое имя'
}
