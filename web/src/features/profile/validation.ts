// Правила полей профиля — те же, что в контракте (UpdateMeRequest в api/openapi.yaml).
// Коды совпадают с FieldErrorCode сервера: клиентские и серверные ошибки показываются
// одними текстами.

import type { S } from '@/api'

export type ProfileField = 'name' | 'email'
export type FieldCode = S['FieldErrorCode']
export type ProfileErrors = Partial<Record<ProfileField, FieldCode>>

export const NAME_MAX = 64
export const EMAIL_MAX = 254

// Простой формат: что-то@что-то.что-то, без пробелов. Точную проверку делает сервер.
const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

/** Длина в символах Unicode (эмодзи и кириллица — по одному). */
function chars(value: string): number {
  return Array.from(value).length
}

export function validateName(value: string): FieldCode | null {
  const name = value.trim()
  if (name === '') return 'required'
  if (chars(name) > NAME_MAX) return 'too_long'
  return null
}

/** Email необязателен: пустой — без ошибки (пустое значение удаляет email). */
export function validateEmail(value: string): FieldCode | null {
  const email = value.trim()
  if (email === '') return null
  if (chars(email) > EMAIL_MAX) return 'too_long'
  if (!EMAIL_RE.test(email)) return 'invalid_format'
  return null
}

const FIELD_TEXTS: Record<ProfileField, Partial<Record<FieldCode, string>>> = {
  name: {
    required: 'Введите имя',
    too_short: 'Введите имя',
    too_long: `Не длиннее ${NAME_MAX} символов`,
    invalid: 'Недопустимое имя',
  },
  email: {
    invalid_format: 'Проверьте адрес: например, name@example.com',
    invalid: 'Проверьте адрес: например, name@example.com',
    too_long: `Не длиннее ${EMAIL_MAX} символов`,
  },
}

/** Текст ошибки поля по коду; для незнакомого кода — общий. */
export function fieldMessage(field: ProfileField, code: FieldCode): string {
  return FIELD_TEXTS[field][code] ?? 'Проверьте поле'
}

export const PROFILE_TEXT = {
  saved: 'Сохранено',
  saveFailed: 'Не удалось сохранить. Попробуйте ещё раз',
} as const
