// Тексты ошибок экранов входа и регистрации. Коды полей — FieldErrorCode контракта
// (и клиентский `mismatch`), коды запросов — ApiErrorCode.

import type { FieldCode, RegisterField } from './validation'
import { LOGIN_MAX, LOGIN_MIN, NAME_MAX, PASSWORD_MIN } from './validation'

type FieldTexts = Partial<Record<FieldCode, string>>

const FIELD_TEXTS: Record<RegisterField, FieldTexts> = {
  name: {
    required: 'Введите имя',
    too_short: 'Введите имя',
    too_long: `Не длиннее ${NAME_MAX} символов`,
    invalid: 'Недопустимое имя',
  },
  login: {
    required: 'Введите логин',
    too_short: `Не короче ${LOGIN_MIN} символов`,
    too_long: `Не длиннее ${LOGIN_MAX} символов`,
    invalid_format: 'Только латинские буквы, цифры и _',
    invalid: 'Только латинские буквы, цифры и _',
    taken: 'Логин занят',
  },
  password: {
    required: 'Введите пароль',
    too_short: `Не короче ${PASSWORD_MIN} символов`,
    too_long: 'Слишком длинный пароль',
  },
  passwordConfirm: {
    required: 'Повторите пароль',
    mismatch: 'Пароли не совпадают',
  },
  email: {
    invalid_format: 'Проверьте адрес: например, name@example.com',
    invalid: 'Проверьте адрес: например, name@example.com',
    too_long: 'Слишком длинный адрес',
  },
}

/** Если для поля нет своего текста (новый код сервера). */
const GENERIC_FIELD_TEXTS: FieldTexts = {
  required: 'Заполните поле',
  too_short: 'Слишком короткое значение',
  too_long: 'Слишком длинное значение',
  invalid_format: 'Неверный формат',
  invalid: 'Недопустимое значение',
  taken: 'Уже занято',
}

/** Текст ошибки поля по его коду. */
export function fieldMessage(field: RegisterField, code: FieldCode): string {
  return FIELD_TEXTS[field][code] ?? GENERIC_FIELD_TEXTS[code] ?? 'Проверьте поле'
}

/**
 * «через 45 с», «через 2 мин» (DESIGN A1: «Попробуйте через 1 мин»). Число и единица —
 * через неразрывный пробел, чтобы «с» не уезжала на новую строку.
 */
export function formatRetryIn(seconds: number): string {
  const s = Math.max(1, Math.ceil(seconds))
  if (s < 60) return `через ${s}\u00a0с`
  return `через ${Math.ceil(s / 60)}\u00a0мин`
}

/** Повтор после 429 без `retryAfter` — через минуту (как окно лимита на сервере). */
export const DEFAULT_RETRY_AFTER = 60

export const AUTH_TEXT = {
  invalidCredentials: 'Неверный логин или пароль',
  rateLimited: (seconds: number) => `Слишком много попыток. Попробуйте ${formatRetryIn(seconds)}`,
  /** 429 без паузы (`retry_after: 0` или дата в прошлом). */
  rateLimitedNow: 'Слишком много попыток. Попробуйте ещё раз',
  network: 'Нет соединения с сервером. Проверьте интернет и попробуйте ещё раз',
  loginFailed: 'Не удалось войти. Попробуйте ещё раз',
  registerFailed: 'Не удалось создать аккаунт. Попробуйте ещё раз',
  registerCheckFields: 'Проверьте данные и попробуйте ещё раз',
  logoutNetwork: 'Не удалось выйти. Проверьте соединение',
  logoutFailed: 'Не удалось выйти. Попробуйте ещё раз',
  sessionExpired: 'Сессия истекла. Войдите снова',
} as const
