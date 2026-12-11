// Постановка и снятие реакции.
//
// У пользователя одна реакция на сообщение: та же эмодзи снимает (`api.reactions.remove`),
// другая — заменяет (`api.reactions.set`). Показ оптимистичный: стор окна меняется сразу.
//
// По каждому сообщению запросы идут цепочкой — одновременно не больше одного. Нажатия
// меняют только «желаемую» реакцию; когда текущий запрос завершился, уходит последнее
// желаемое, если оно отличается от подтверждённого сервером. Так поздний ответ на
// прежнее нажатие (например, PUT после повторов) не перебивает последнее нажатие.
// Пока цепочка идёт, показывается желаемое поверх серверного; в стор серверное значение
// попадает, только когда оно совпало с желаемым. Если запрос за последнее желаемое
// упал (после повторов withRetry) — откат к подтверждённому серверному значению и тост.

import { api, withRetry, type S } from '@/api'
import {
  getConversation,
  myReaction,
  toggleReaction,
  withMyReaction,
  type Emoji,
} from '@/entities/message'
import { useSessionStore } from '@/entities/session'
import { toast } from '@/shared/ui'

type Reactions = S['Reaction'][]

interface Chain {
  chatId: number
  meId: number
  /** Какой должна стать моя реакция: эмодзи или null — снять. */
  desired: Emoji | null
  /** Последнее известное серверное значение (ответ, событие, состояние до нажатий). */
  confirmed: Reactions
}

const chains = new Map<number, Chain>()

function currentReactions(messageId: number): Reactions | null {
  const { items } = getConversation()
  return items.find((m) => m.id === messageId)?.reactions ?? null
}

/** Отправлять последнее желаемое, пока оно расходится с подтверждённым сервером. */
async function pump(messageId: number, chain: Chain): Promise<void> {
  for (;;) {
    // Сессия сменилась (выход, вход другим) — не отправлять чужое с новой кукой.
    if (!sameSession(chain)) {
      finish(messageId, chain)
      return
    }
    const want = chain.desired
    if (myReaction(chain.confirmed, chain.meId) === want) break
    // Оба запроса идемпотентны: при 5xx, 429 и обрыве их можно повторить (withRetry).
    try {
      const result = await withRetry(() => {
        if (!sameSession(chain)) throw new SessionChanged()
        return want === null
          ? api.reactions.remove(messageId)
          : api.reactions.set(messageId, { emoji: want })
      })
      chain.confirmed = result.reactions
    } catch (e) {
      if (e instanceof SessionChanged) {
        finish(messageId, chain)
        return
      }
      // Пока шёл запрос, нажали ещё раз — попробуем отправить новое желаемое.
      if (chain.desired !== want) continue
      if (!finish(messageId, chain)) return
      getConversation().setReactions(chain.chatId, messageId, chain.confirmed)
      toast.show({
        tone: 'error',
        text: want === null ? 'Не удалось убрать реакцию' : 'Не удалось поставить реакцию',
      })
      return
    }
  }
  if (finish(messageId, chain)) {
    getConversation().setReactions(chain.chatId, messageId, chain.confirmed)
  }
}

/** Цепочка начата в текущей сессии. */
function sameSession(chain: Chain): boolean {
  return useSessionStore.getState().user?.id === chain.meId
}

/** Повтор прерван: пользователь сменился. */
class SessionChanged extends Error {}

/** Снять цепочку; false — её уже сбросили (`resetReactions`), показ не трогать. */
function finish(messageId: number, chain: Chain): boolean {
  if (chains.get(messageId) !== chain) return false
  chains.delete(messageId)
  return true
}

/**
 * Нажатие на эмодзи у сообщения открытого чата. Сообщение должно быть в окне (системным
 * сообщениям действия не показываются).
 */
export function reactToMessage(
  chatId: number,
  messageId: number,
  emoji: Emoji,
  meId: number,
): void {
  const current = currentReactions(messageId)
  if (current === null) return
  const { next } = toggleReaction(current, emoji, meId)
  const desired = myReaction(next, meId)
  getConversation().setReactions(chatId, messageId, next)

  const chain = chains.get(messageId)
  if (chain) {
    chain.desired = desired
    return
  }
  const started: Chain = { chatId, meId, desired, confirmed: current }
  chains.set(messageId, started)
  void pump(messageId, started)
}

/**
 * Реакции сообщения от сервера (`message.reaction`): заменяют показанные. Пока по
 * сообщению идёт цепочка — становятся подтверждённым значением, а показ остаётся
 * желаемым поверх них.
 */
export function receiveReactions(chatId: number, messageId: number, reactions: Reactions): void {
  const chain = chains.get(messageId)
  if (!chain) {
    getConversation().setReactions(chatId, messageId, reactions)
    return
  }
  chain.confirmed = reactions
  getConversation().setReactions(
    chatId,
    messageId,
    withMyReaction(reactions, chain.desired, chain.meId),
  )
}

/** Сбросить цепочки (выход из сессии, тесты). */
export function resetReactions(): void {
  chains.clear()
}
