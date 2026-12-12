// Тексты системных сообщений (api/schemas/SystemEvent.yaml, DESIGN.md §2.2 «Системное
// сообщение»). Один источник текстов для превью в списке чатов и для ленты переписки.
//
// Действующее лицо — `Message.author_id`. Род пользователя нигде не хранится, а форма имени
// неизвестна, поэтому имена не склоняются и пол не угадывается: имя всегда в именительном
// падеже и стоит подлежащим («Иван теперь в группе»), после тире («Новый владелец группы —
// Иван») или после двоеточия («Из группы удалили: Иван»). Глагол прошедшего времени — только
// при «Вы» («Вы создали группу») или в неопределённо-личной форме («удалили»). В чужих
// действиях имя действующего лица намеренно опускается. Текущий пользователь — «Вы» / «Вас».

import type { S } from '@/api'

type SystemMessage = Pick<S['Message'], 'author_id' | 'system'>

export interface SystemTextContext {
  /** Текущий пользователь; null — неизвестен (тогда «Вы» не подставляется). */
  meId: number | null
  /** Тип чата: звонок в группе — «Звонок завершён · …», в личном — «Звонок · …». */
  chatType: S['Chat']['type']
  /** Имя по id; undefined — ещё не загружено (см. ensureUsers в entities/user). */
  nameOf: (userId: number) => string | undefined
}

/** Подпись, пока имя не загрузилось. */
const UNKNOWN_NAME = 'Участник'

/** «45 с», «12 мин», «1 ч 5 мин». */
export function formatCallDuration(totalSec: number): string {
  const sec = Math.max(0, Math.round(totalSec))
  if (sec < 60) return `${sec} с`
  const minutes = Math.round(sec / 60)
  if (minutes < 60) return `${minutes} мин`
  const hours = Math.floor(minutes / 60)
  const rest = minutes % 60
  return rest === 0 ? `${hours} ч` : `${hours} ч ${rest} мин`
}

/** «Анна», «Анна и Олег», «Анна, Олег и Маша». */
function joinNames(names: string[]): string {
  if (names.length <= 1) return names[0] ?? ''
  return `${names.slice(0, -1).join(', ')} и ${names.at(-1)}`
}

/** Текст системного сообщения; пустая строка — сообщение не системное. */
export function systemEventText(message: SystemMessage, ctx: SystemTextContext): string {
  const event = message.system
  if (!event) return ''

  const isMe = (id: number) => ctx.meId !== null && id === ctx.meId
  const name = (id: number) => ctx.nameOf(id) ?? UNKNOWN_NAME
  const actorIsMe = isMe(message.author_id)

  switch (event.event) {
    case 'group_created':
      return actorIsMe ? 'Вы создали группу' : `Создатель группы — ${name(message.author_id)}`
    case 'members_added': {
      if (actorIsMe) return `Вы добавили в группу: ${joinNames(event.user_ids.map(name))}`
      // «Вы» — первым, остальные в исходном порядке.
      const others = event.user_ids.filter((id) => !isMe(id)).map(name)
      const subjects = others.length < event.user_ids.length ? ['Вы', ...others] : others
      return `${joinNames(subjects)} теперь в группе`
    }
    case 'member_removed':
      if (actorIsMe) return `Вы удалили из группы: ${name(event.user_id)}`
      if (isMe(event.user_id)) return 'Вас удалили из группы'
      return `Из группы удалили: ${name(event.user_id)}`
    case 'member_left':
      return actorIsMe ? 'Вы вышли из группы' : `${name(message.author_id)} больше не в группе`
    case 'group_renamed':
      return actorIsMe
        ? `Вы переименовали группу в «${event.title}»`
        : `Новое название группы — «${event.title}»`
    case 'owner_changed':
      if (actorIsMe) return `Вы передали группу. Новый владелец — ${name(event.user_id)}`
      if (isMe(event.user_id)) return 'Вы теперь владелец группы'
      return `Новый владелец группы — ${name(event.user_id)}`
    case 'call_ended': {
      const duration = formatCallDuration(event.duration_sec)
      return ctx.chatType === 'group' ? `Звонок завершён · ${duration}` : `Звонок · ${duration}`
    }
    case 'call_missed':
      // Автор — звонивший: у него это исходящий звонок, у вызываемого — пропущенный.
      if (!actorIsMe) return 'Пропущенный звонок'
      return `Исходящий звонок · ${OUTGOING_REASON[event.reason]}`
  }
}

const OUTGOING_REASON: Record<S['SystemCallMissed']['reason'], string> = {
  no_answer: 'нет ответа',
  declined: 'отклонён',
  cancelled: 'отменён',
  busy: 'занято',
}

/** Пропущенный звонок для текущего пользователя (красное превью «Пропущенный звонок»). */
export function isMissedCallFor(
  message: Pick<S['Message'], 'author_id' | 'system'>,
  meId: number | null,
): boolean {
  return message.system?.event === 'call_missed' && message.author_id !== meId
}

/** Id пользователей, чьи имена нужны для текста системного сообщения. */
export function systemEventUserIds(message: SystemMessage): number[] {
  const event = message.system
  if (!event) return []
  switch (event.event) {
    case 'members_added':
      return [message.author_id, ...event.user_ids]
    case 'member_removed':
    case 'owner_changed':
      return [message.author_id, event.user_id]
    case 'call_ended':
    case 'call_missed':
      return []
    default:
      return [message.author_id]
  }
}
