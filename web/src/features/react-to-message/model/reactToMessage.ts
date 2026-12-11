// Постановка и снятие реакции.
//
// У пользователя одна реакция на сообщение: та же эмодзи снимает (`api.reactions.remove`),
// другая — заменяет (`api.reactions.set`). Показ оптимистичный: стор окна меняется сразу.
// Источник истины — ответ сервера (`MessageReactions`) и событие `message.reaction`:
// побеждает последнее пришедшее серверное значение.
//
// Быстрые нажатия подряд: в стор попадает ответ только на последнее из них, ответы на
// прежние лишь обновляют «последнее серверное значение». Если последний запрос упал —
// откат к последнему серверному значению (ответ, событие или состояние до нажатий) и тост.
// Сетевые и серверные сбои перед этим повторяются (withRetry).

import { api, withRetry, type S } from '@/api'
import { getConversation, toggleReaction, type Emoji } from '@/entities/message'
import { toast } from '@/shared/ui'

type Reactions = S['Reaction'][]

interface InFlight {
  /** Номер последнего нажатия по этому сообщению. */
  seq: number
  /** Последнее известное серверное значение — для отката. */
  confirmed: Reactions
}

let nextSeq = 0
const inFlight = new Map<number, InFlight>()

function currentReactions(messageId: number): Reactions | null {
  const { items } = getConversation()
  return items.find((m) => m.id === messageId)?.reactions ?? null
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
  const { next, action } = toggleReaction(current, emoji, meId)
  const seq = ++nextSeq
  const state = inFlight.get(messageId)
  inFlight.set(messageId, { seq, confirmed: state ? state.confirmed : current })
  getConversation().setReactions(chatId, messageId, next)

  // Оба запроса идемпотентны: при 5xx, 429 и обрыве их можно повторить (withRetry).
  const request = withRetry(() =>
    action === 'remove' ? api.reactions.remove(messageId) : api.reactions.set(messageId, { emoji }),
  )

  request.then(
    (result) => {
      const entry = inFlight.get(messageId)
      if (entry && entry.seq !== seq) {
        // Пока шёл запрос, нажали ещё раз: его ответ решит, что показывать.
        entry.confirmed = result.reactions
        return
      }
      inFlight.delete(messageId)
      getConversation().setReactions(result.chat_id, result.message_id, result.reactions)
    },
    () => {
      const entry = inFlight.get(messageId)
      if (!entry || entry.seq !== seq) return
      inFlight.delete(messageId)
      getConversation().setReactions(chatId, messageId, entry.confirmed)
      toast.show({
        tone: 'error',
        text: action === 'remove' ? 'Не удалось убрать реакцию' : 'Не удалось поставить реакцию',
      })
    },
  )
}

/** Реакции сообщения от сервера (`message.reaction`): заменяют показанные. */
export function receiveReactions(chatId: number, messageId: number, reactions: Reactions): void {
  const entry = inFlight.get(messageId)
  if (entry) entry.confirmed = reactions
  getConversation().setReactions(chatId, messageId, reactions)
}
