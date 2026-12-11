// Правила полей входа и регистрации — те же, что в контракте (LoginRequest, RegisterRequest,
// InviteCode в api/openapi.yaml). Чистые функции: значение → код ошибки или null.
// Коды совпадают с FieldErrorCode сервера, чтобы клиентские и серверные ошибки
// показывались одними текстами (messages.ts); `mismatch` — только клиентский.

import type { S } from '@/api'

export type FieldCode = S['FieldErrorCode'] | 'mismatch'

export type LoginField = 'login' | 'password'
export type RegisterField = 'name' | 'login' | 'password' | 'passwordConfirm' | 'email'

export type FieldErrorMap<F extends string> = Partial<Record<F, FieldCode>>

const INVITE_CODE_RE = /^[A-Za-z0-9_-]{16,64}$/
const LOGIN_CHARS_RE = /^[A-Za-z0-9_]+$/
// Простой формат: что-то@что-то.что-то, без пробелов. Точную проверку делает сервер.
const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

export const NAME_MAX = 64
export const LOGIN_MIN = 3
export const LOGIN_MAX = 32
export const PASSWORD_MIN = 8
/** Ограничение bcrypt — байты UTF-8, не символы. */
export const PASSWORD_MAX_BYTES = 72
export const EMAIL_MAX = 254

/** Длина в символах Unicode (эмодзи и кириллица — по одному). */
function chars(value: string): number {
  return Array.from(value).length
}

/** Код инвайта из ссылки по шаблону контракта; иначе запрос не нужен. */
export function isInviteCodeFormat(code: string | undefined): code is string {
  return code !== undefined && INVITE_CODE_RE.test(code)
}

export function validateName(value: string): FieldCode | null {
  const name = value.trim()
  if (name === '') return 'required'
  if (chars(name) > NAME_MAX) return 'too_long'
  return null
}

export function validateLogin(value: string): FieldCode | null {
  const login = value.trim()
  if (login === '') return 'required'
  if (!LOGIN_CHARS_RE.test(login)) return 'invalid_format'
  if (login.length < LOGIN_MIN) return 'too_short'
  if (login.length > LOGIN_MAX) return 'too_long'
  return null
}

export function validatePassword(value: string): FieldCode | null {
  if (value === '') return 'required'
  if (chars(value) < PASSWORD_MIN) return 'too_short'
  if (new TextEncoder().encode(value).length > PASSWORD_MAX_BYTES) return 'too_long'
  return null
}

export function validatePasswordConfirm(password: string, confirm: string): FieldCode | null {
  if (confirm === '') return 'required'
  if (confirm !== password) return 'mismatch'
  return null
}

/** Email необязателен: пустой — без ошибки. */
export function validateEmail(value: string): FieldCode | null {
  const email = value.trim()
  if (email === '') return null
  if (email.length > EMAIL_MAX) return 'too_long'
  if (!EMAIL_RE.test(email)) return 'invalid_format'
  return null
}

export interface LoginValues {
  login: string
  password: string
}

/** Вход: только непустые поля — остальное проверяет сервер (invalid_credentials). */
export function validateLoginForm(values: LoginValues): FieldErrorMap<LoginField> {
  const errors: FieldErrorMap<LoginField> = {}
  if (values.login.trim() === '') errors.login = 'required'
  if (values.password === '') errors.password = 'required'
  return errors
}

export interface RegisterValues {
  name: string
  login: string
  password: string
  passwordConfirm: string
  email: string
}

/** Проверка одного поля регистрации (при уходе из поля). */
export function validateRegisterField(
  field: RegisterField,
  values: RegisterValues,
): FieldCode | null {
  switch (field) {
    case 'name':
      return validateName(values.name)
    case 'login':
      return validateLogin(values.login)
    case 'password':
      return validatePassword(values.password)
    case 'passwordConfirm':
      return validatePasswordConfirm(values.password, values.passwordConfirm)
    case 'email':
      return validateEmail(values.email)
  }
}

/** Порядок полей на экране: по нему выбирается поле для фокуса после ошибки. */
export const REGISTER_FIELDS: readonly RegisterField[] = [
  'name',
  'login',
  'password',
  'passwordConfirm',
  'email',
]

export function validateRegisterForm(values: RegisterValues): FieldErrorMap<RegisterField> {
  const errors: FieldErrorMap<RegisterField> = {}
  for (const field of REGISTER_FIELDS) {
    const code = validateRegisterField(field, values)
    if (code) errors[field] = code
  }
  return errors
}
