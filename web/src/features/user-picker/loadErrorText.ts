import { isApiError } from '@/api'

/** Текст ошибки загрузки списка. */
export function loadErrorText(e: unknown): string {
  return isApiError(e, 'network')
    ? 'Нет соединения с сервером. Проверьте интернет'
    : 'Не удалось загрузить список'
}
