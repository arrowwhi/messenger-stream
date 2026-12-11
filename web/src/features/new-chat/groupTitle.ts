// Название группы: 1–64 символа юникода после обрезки пробелов по краям (контракт:
// CreateGroupChatRequest.title, UpdateChatRequest.title). Тексты ошибок — по кодам
// FieldErrorCode, как в features/auth/messages.ts.

import { isApiError, type FieldErrors, type S } from '@/api'

export const GROUP_TITLE_MAX = 64

/** Название без пробелов по краям. */
export function normalizeGroupTitle(raw: string): string {
  return raw.trim()
}

/** Код ошибки названия или null, если название подходит. */
export function checkGroupTitle(raw: string): S['FieldErrorCode'] | null {
  const title = normalizeGroupTitle(raw)
  if (title === '') return 'required'
  if (Array.from(title).length > GROUP_TITLE_MAX) return 'too_long'
  return null
}

const TITLE_TEXTS: Partial<Record<S['FieldErrorCode'], string>> = {
  required: 'Введите название группы',
  too_short: 'Введите название группы',
  too_long: `Не длиннее ${GROUP_TITLE_MAX} символов`,
}

const MEMBER_TEXTS: Partial<Record<S['FieldErrorCode'], string>> = {
  not_found: 'Кого-то из выбранных уже нет. Обновите список и выберите снова',
  self: 'Себя добавлять не нужно',
  required: 'Выберите участников',
}

const GENERIC_TEXT = 'Проверьте значение'

export function groupTitleMessage(code: S['FieldErrorCode']): string {
  return TITLE_TEXTS[code] ?? (code === 'invalid' ? 'Недопустимое название' : GENERIC_TEXT)
}

export function memberIdsMessage(code: S['FieldErrorCode']): string {
  return MEMBER_TEXTS[code] ?? GENERIC_TEXT
}

/** Ошибки полей формы группы из ответа сервера (только известные поля). */
export function groupFieldErrors(fields: FieldErrors): { title?: string; members?: string } {
  const result: { title?: string; members?: string } = {}
  if (fields.title) result.title = groupTitleMessage(fields.title)
  const members = fields.member_ids ?? fields.user_ids
  if (members) result.members = memberIdsMessage(members)
  return result
}

/** Текст тоста для ошибки запроса, не относящейся к полям. */
export function requestErrorText(e: unknown, fallback: string): string {
  if (isApiError(e, 'network')) return 'Нет соединения с сервером. Попробуйте ещё раз'
  if (isApiError(e, 'rate_limited')) return 'Слишком много запросов. Попробуйте чуть позже'
  if (isApiError(e) && e.status >= 400 && e.status < 500 && e.code !== 'http_error') {
    return e.message || fallback
  }
  return fallback
}
