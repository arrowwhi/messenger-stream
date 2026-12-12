// Мост между лёгкой частью приложения (каркас, шапка чата) и слоем звонка, который
// грузится отдельным чанком после входа (app/call). Здесь только данные и ссылки на
// действия — ни движка, ни экранов звонка: модуль попадает в основной бандл.

import type { ReactNode } from 'react'
import { create } from 'zustand'

export interface CallEntryState {
  /** Слой звонка загружен: кнопка звонка активна. */
  ready: boolean
  /**
   * Слой звонка не загрузился (сеть): кнопка активна и по нажатию грузит его снова
   * (повтор идёт и сам, по таймеру).
   */
  loadFailed: boolean
  retryLoad: (() => void) | null
  /** Чат текущего звонка (вход, вызов, разговор); null — звонка нет. */
  chatId: number | null
  /** Пользователь в звонке или входит в него (кнопка в другом чате неактивна). */
  busy: boolean
  /**
   * Начать звонок в чате: группа — вход в комнату, личный — вызов. Зовите синхронно из
   * обработчика нажатия: вход запрашивает микрофон, Safari требует жест.
   */
  start: ((chatId: number, kind: 'direct' | 'group') => void) | null
  /** Развернуть свёрнутый звонок. */
  expand: (() => void) | null
  /** Слоты каркаса: развёрнутый звонок и свёрнутая полоса (элементы уже внутри CallProvider). */
  stage: ReactNode
  bar: ReactNode
  /** Звонок или входящий вызов на экране: на низком экране каркас скрывает список чатов. */
  focus: boolean
}

const INITIAL: CallEntryState = {
  ready: false,
  loadFailed: false,
  retryLoad: null,
  chatId: null,
  busy: false,
  start: null,
  expand: null,
  stage: null,
  bar: null,
  focus: false,
}

export const useCallEntry = create<CallEntryState>()(() => ({ ...INITIAL }))

/**
 * Слой звонка размонтирован (выход из аккаунта): всё к начальному состоянию. Состояние
 * загрузки чанка ведёт CallShell, его не трогаем.
 */
export function resetCallEntry(): void {
  const { loadFailed, retryLoad } = useCallEntry.getState()
  useCallEntry.setState({ ...INITIAL, loadFailed, retryLoad })
}
