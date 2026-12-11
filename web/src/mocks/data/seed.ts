// Исходные данные подставного сервера. Чистые данные без побочных эффектов:
// всё вычисляется детерминированно от фиксированной опорной даты, без Math.random
// и текущего времени, поэтому каждый запуск видит одно и то же.

import type { components } from '../../api/generated/rest'

type S = components['schemas']

export interface SeedUser {
  user: S['User']
  password: string
  /** `Me.email`; нет поля — null. */
  email?: string | null
}

export interface SeedChat {
  id: number
  type: 'direct' | 'group'
  title: string | null
  /** У личного чата — создатель (в контракте `Chat.owner_id` не null). */
  ownerId: number
  createdAt: string
  memberIds: number[]
  /** userId → id последнего прочитанного сообщения (0 — ничего не прочитано). */
  lastRead: Record<number, number>
}

export interface SeedInvite {
  invite: S['Invite']
  ownerId: number
}

export interface Seed {
  users: SeedUser[]
  chats: SeedChat[]
  /** Все сообщения всех чатов по возрастанию id; `Reaction.mine` = false. */
  messages: S['Message'][]
  invites: SeedInvite[]
}

/** Один тестовый пароль на всех пользователей seed. */
export const SEED_PASSWORD = 'mock-stream-2026'

/** Пользователь, под которым удобно входить в сценариях (Анна); сессия изначально пуста. */
export const DEFAULT_USER_ID = 1

/** Группа с длинной историей (200+ сообщений). */
export const LONG_HISTORY_CHAT_ID = 21

// Опорная дата: 1 декабря 2026, 09:00 UTC. Время в seed — минуты от неё.
const BASE_MS = Date.UTC(2026, 11, 1, 9, 0, 0)
const DAY = 24 * 60

function at(minute: number): string {
  return new Date(BASE_MS + minute * 60_000).toISOString().replace('.000Z', 'Z')
}

/** Детерминированный UUID v4 по номеру — client_id сообщений seed. */
function seedClientId(n: number): string {
  return `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`
}

const people: [login: string, name: string][] = [
  ['anna', 'Анна Смирнова'],
  ['oleg', 'Олег Ким'],
  ['maria', 'Мария Иванова'],
  ['dmitry', 'Дмитрий Орлов'],
  ['katya', 'Екатерина Белова'],
  ['sergey', 'Сергей Волков'],
  ['lena', 'Елена Новикова'],
  ['pavel', 'Павел Морозов'],
]

const users: SeedUser[] = people.map(([login, name], i) => ({
  user: { id: i + 1, login, name },
  password: SEED_PASSWORD,
  // У половины пользователей email есть, у половины — нет (`Me.email: null`).
  email: i % 2 === 0 ? `${login}@example.org` : null,
}))

const ANNA = 1
const OLEG = 2
const MARIA = 3
const DMITRY = 4
const KATYA = 5
const SERGEY = 6
const LENA = 7
const PAVEL = 8

// Черновик сообщения: ссылки на другие сообщения — по ключу, id назначаются потом
// по времени, как на сервере (id растёт глобально по всем чатам).
interface Draft {
  key?: string
  chatId: number
  authorId: number
  minute: number
  text?: string
  system?: S['SystemEvent']
  replyTo?: string
  /** Реакции в порядке первой постановки; user_ids — в порядке постановки. */
  reactions?: [S['Emoji'], number[]][]
}

interface ChatDraft extends Omit<SeedChat, 'createdAt' | 'lastRead'> {
  createdMinute: number
  /** userId → ключ последнего прочитанного сообщения; отсутствие — ничего не прочитано. */
  lastRead: Record<number, string>
}

const drafts: Draft[] = []
const chatDrafts: ChatDraft[] = []

function say(
  chatId: number,
  authorId: number,
  minute: number,
  text: string,
  extra: Pick<Draft, 'key' | 'replyTo' | 'reactions'> = {},
): void {
  drafts.push({ chatId, authorId, minute, text, ...extra })
}

function event(
  chatId: number,
  authorId: number,
  minute: number,
  system: S['SystemEvent'],
  key?: string,
): void {
  drafts.push({ chatId, authorId, minute, system, key })
}

// --- Личный чат Анна — Олег: ответ, реакции, звонки, непрочитанные у Анны. ---
chatDrafts.push({
  id: 10,
  type: 'direct',
  title: null,
  ownerId: ANNA,
  createdMinute: 30,
  memberIds: [ANNA, OLEG],
  lastRead: { [ANNA]: 'd10-read', [OLEG]: 'd10-last' },
})
say(10, OLEG, 2 * DAY + 60, 'Привет! Ты в субботу свободна?', { key: 'd10-q' })
say(10, ANNA, 2 * DAY + 64, 'Привет! Да, а что?')
say(10, OLEG, 2 * DAY + 65, 'Хотим в поход, присоединяйся')
say(10, ANNA, 2 * DAY + 70, 'Свободна после обеда', {
  replyTo: 'd10-q',
  reactions: [['👍', [OLEG]]],
})
event(10, OLEG, 3 * DAY + 600, { event: 'call_missed', reason: 'no_answer' })
event(10, ANNA, 3 * DAY + 650, { event: 'call_ended', duration_sec: 754 })
say(10, OLEG, 3 * DAY + 652, 'Тогда договорились', {
  key: 'd10-read',
  reactions: [['❤️', [ANNA]]],
})
say(10, OLEG, 9 * DAY + 420, 'Ты взяла фонарик?')
say(10, OLEG, 9 * DAY + 421, 'И спальник не забудь', { key: 'd10-last' })

// --- Личный чат Мария — Анна: создала Мария, звонки отклонены и «занято». ---
chatDrafts.push({
  id: 11,
  type: 'direct',
  title: null,
  ownerId: MARIA,
  createdMinute: DAY + 100,
  memberIds: [MARIA, ANNA],
  lastRead: { [MARIA]: 'd11-maria', [ANNA]: 'd11-last' },
})
say(11, MARIA, DAY + 100, 'Аня, привет! Скинешь рецепт пирога?')
say(11, ANNA, DAY + 130, 'Конечно, вечером пришлю', { key: 'd11-maria' })
event(11, ANNA, 4 * DAY + 900, { event: 'call_missed', reason: 'declined' })
event(11, MARIA, 4 * DAY + 960, { event: 'call_missed', reason: 'busy' })
say(11, MARIA, 4 * DAY + 962, 'Перезвоню позже')
say(11, ANNA, 4 * DAY + 980, 'Хорошо, жду', { key: 'd11-last' })

// --- Пустой личный чат Анна — Дмитрий: виден только Анне (создателю). ---
chatDrafts.push({
  id: 12,
  type: 'direct',
  title: null,
  ownerId: ANNA,
  createdMinute: 8 * DAY + 200,
  memberIds: [ANNA, DMITRY],
  lastRead: {},
})

// --- Группа «Поход вдоль реки» (создана как «Поход на выходных», потом переименована):
// системные события, ответ, реакции, непрочитанные. ---
chatDrafts.push({
  id: 20,
  type: 'group',
  title: 'Поход вдоль реки',
  ownerId: ANNA,
  createdMinute: 2 * DAY + 600,
  memberIds: [ANNA, OLEG, MARIA, DMITRY, KATYA],
  lastRead: {
    [ANNA]: 'g20-read',
    [OLEG]: 'g20-last',
    [MARIA]: 'g20-read',
    [DMITRY]: 'g20-last',
    [KATYA]: 'g20-call',
  },
})
event(20, ANNA, 2 * DAY + 600, { event: 'group_created' })
event(20, ANNA, 2 * DAY + 600, { event: 'members_added', user_ids: [OLEG, MARIA, DMITRY, KATYA] })
say(20, ANNA, 2 * DAY + 605, 'Всем привет! Обсуждаем маршрут здесь', { key: 'g20-hello' })
say(20, DMITRY, 2 * DAY + 610, 'Я за маршрут вдоль реки')
say(20, KATYA, 2 * DAY + 612, 'Отличная идея!', {
  replyTo: 'g20-hello',
  reactions: [
    ['🔥', [ANNA, OLEG]],
    ['😂', [DMITRY]],
  ],
})
event(20, ANNA, 2 * DAY + 615, { event: 'group_renamed', title: 'Поход вдоль реки' })
say(20, OLEG, 5 * DAY + 300, 'Кто берёт палатку?')
say(20, MARIA, 5 * DAY + 310, 'Я возьму', { reactions: [['👍', [OLEG, ANNA, KATYA]]] })
event(20, DMITRY, 6 * DAY + 1200, { event: 'call_ended', duration_sec: 1830 }, 'g20-call')
say(20, ANNA, 6 * DAY + 1210, 'Спасибо всем, созвон был полезный', { key: 'g20-read' })
say(20, DMITRY, 9 * DAY + 500, 'Сбор в 8 утра у станции')
say(20, KATYA, 9 * DAY + 520, 'Я опоздаю минут на 10')
say(20, OLEG, 9 * DAY + 530, 'Ок, подождём', { key: 'g20-last' })

// --- Группа «Книжный клуб»: длинная история, вышедшие и удалённые, смена владельца. ---
const BOOK_PHRASES = [
  'Дочитал вторую часть, впечатления смешанные',
  'Кто уже начал новую книгу?',
  'Мне понравился финал, хотя он открытый',
  'Предлагаю следующей взять что-нибудь из классики',
  'Глава про детство героя — лучшая',
  'Не успеваю, дайте ещё неделю',
  'Перевод местами странный, читаю в оригинале',
  'А мне показалось, что автор затянул середину',
  'Давайте встретимся в кафе в четверг',
  'Согласна, персонажи очень живые',
  'Нашёл интервью автора, скину ссылку',
  'Голосую за фантастику в следующем месяце',
  'Кто-нибудь заметил отсылку к Чехову?',
  'Прочитала за выходные, не могла оторваться',
  'Мне кажется, второстепенные герои интереснее главного',
  'Аудиокнига тоже хорошая, чтец отличный',
  'Сколько у нас осталось до обсуждения?',
  'Добавил книгу в общий список',
  'Эпилог всё объяснил',
  'Спорный выбор, но мне зашло',
  'Можно я в этот раз выберу книгу?',
  'Беру бумажную в библиотеке',
  'Обсуждение переносим на субботу',
  'Цитата на сорок второй странице — огонь',
]

chatDrafts.push({
  id: LONG_HISTORY_CHAT_ID,
  type: 'group',
  title: 'Книжный клуб',
  ownerId: LENA,
  createdMinute: 0,
  memberIds: [SERGEY, ANNA, LENA, PAVEL],
  lastRead: {
    [SERGEY]: 'b219',
    [ANNA]: 'b199',
    [LENA]: 'b210',
    [PAVEL]: 'b150',
  },
})
event(LONG_HISTORY_CHAT_ID, SERGEY, 0, { event: 'group_created' })
event(LONG_HISTORY_CHAT_ID, SERGEY, 0, {
  event: 'members_added',
  user_ids: [ANNA, OLEG, KATYA, LENA, PAVEL],
})

/** Реплика номер i длинной истории: текст, реакции и ответы считаются от i. */
function bookMessage(i: number, authors: number[], minute: number, prefix: string): Draft {
  const authorId = authors[i % authors.length]!
  const others = authors.filter((id) => id !== authorId)
  const reactions: [S['Emoji'], number[]][] = []
  if (i % 7 === 3) reactions.push(['👍', others.slice(0, 2)])
  if (i % 11 === 5) reactions.push(['❤️', others.slice(-1)])
  if (i % 13 === 8) reactions.push(['😂', others.slice(0, 1)])
  return {
    key: `${prefix}${i}`,
    chatId: LONG_HISTORY_CHAT_ID,
    authorId,
    minute,
    text: BOOK_PHRASES[(i * 7) % BOOK_PHRASES.length]!,
    replyTo: i > 0 && i % 15 === 0 ? `${prefix}${i - 1}` : undefined,
    reactions: reactions.length > 0 ? reactions : undefined,
  }
}

const LONG_HISTORY_SIZE = 220
// Первые 30 реплик — ещё с Олегом и Катей, потом Катю удаляют, Олег выходит,
// Сергей передаёт группу Елене.
const EARLY_AUTHORS = [SERGEY, ANNA, OLEG, LENA, KATYA, PAVEL]
const LATE_AUTHORS = [SERGEY, ANNA, LENA, PAVEL]
let bookMinute = 60
for (let i = 0; i < LONG_HISTORY_SIZE; i++) {
  if (i === 30) {
    event(LONG_HISTORY_CHAT_ID, SERGEY, bookMinute, { event: 'member_removed', user_id: KATYA })
    event(LONG_HISTORY_CHAT_ID, OLEG, bookMinute + 5, { event: 'member_left' })
    event(LONG_HISTORY_CHAT_ID, SERGEY, bookMinute + 10, { event: 'owner_changed', user_id: LENA })
    bookMinute += 15
  }
  drafts.push(bookMessage(i, i < 30 ? EARLY_AUTHORS : LATE_AUTHORS, bookMinute, 'b'))
  bookMinute += 10 + ((i * 37) % 50)
}

// --- Сборка: id по времени, затем ссылки по ключам. ---

const FIRST_MESSAGE_ID = 1001

function build(): Pick<Seed, 'chats' | 'messages'> {
  const ordered = drafts
    .map((d, index) => ({ d, index }))
    .sort((a, b) => a.d.minute - b.d.minute || a.index - b.index)
    .map(({ d }) => d)

  const byKey = new Map<string, S['Message']>()
  const messages: S['Message'][] = ordered.map((d, i) => {
    const id = FIRST_MESSAGE_ID + i
    let replyTo: S['ReplyPreview'] | null = null
    if (d.replyTo !== undefined) {
      const target = byKey.get(d.replyTo)
      if (!target || target.kind !== 'text' || target.text === null) {
        throw new Error(`seed: неверная ссылка ответа ${d.replyTo}`)
      }
      replyTo = { id: target.id, author_id: target.author_id, text: target.text }
    }
    const message: S['Message'] = d.system
      ? {
          id,
          chat_id: d.chatId,
          author_id: d.authorId,
          kind: 'system',
          text: null,
          reply_to: null,
          system: d.system,
          reactions: [],
          client_id: null,
          created_at: at(d.minute),
        }
      : {
          id,
          chat_id: d.chatId,
          author_id: d.authorId,
          kind: 'text',
          text: d.text ?? '',
          reply_to: replyTo,
          system: null,
          reactions: (d.reactions ?? []).map(([emoji, userIds]) => ({
            emoji,
            count: userIds.length,
            mine: false,
            user_ids: userIds,
          })),
          client_id: seedClientId(id),
          created_at: at(d.minute),
        }
    if (d.key !== undefined) byKey.set(d.key, message)
    return message
  })

  const chats: SeedChat[] = chatDrafts.map(({ createdMinute, lastRead, ...chat }) => ({
    ...chat,
    createdAt: at(createdMinute),
    lastRead: Object.fromEntries(
      chat.memberIds.map((userId) => {
        const key = lastRead[userId]
        if (key === undefined) return [userId, 0]
        const message = byKey.get(key)
        if (!message) throw new Error(`seed: неизвестное сообщение ${key}`)
        return [userId, message.id]
      }),
    ),
  }))

  return { chats, messages }
}

const invites: SeedInvite[] = [
  {
    ownerId: ANNA,
    invite: {
      id: 1,
      code: 'Hq8sNc4Jd1VbE6uA',
      status: 'used',
      used_by: { id: PAVEL, login: 'pavel', name: 'Павел Морозов' },
      created_at: at(-20 * DAY),
      used_at: at(-19 * DAY),
    },
  },
  {
    ownerId: ANNA,
    invite: {
      id: 2,
      code: 'mK3vQ9xZ2pLwR7tY',
      status: 'active',
      used_by: null,
      created_at: at(5 * DAY),
      used_at: null,
    },
  },
  {
    ownerId: OLEG,
    invite: {
      id: 3,
      code: 'Tz5Wf0Gk7Ry2Mx9P',
      status: 'active',
      used_by: null,
      created_at: at(7 * DAY),
      used_at: null,
    },
  },
]

export const seed: Seed = { users, ...build(), invites }

/**
 * Дополнительные реплики «Книжного клуба» для сценария `long-history`: `count` сообщений
 * после `afterMessageId`, по 30 секунд между ними после `afterTime`: время растёт вместе с id,
 * а 1000 реплик укладываются в ~8 часов после последнего сообщения seed. Чистая функция.
 */
export function extraLongHistory(
  count: number,
  afterMessageId: number,
  afterTime: string,
): S['Message'][] {
  const start = Date.parse(afterTime)
  return Array.from({ length: count }, (_, i) => {
    const d = bookMessage(LONG_HISTORY_SIZE + i, LATE_AUTHORS, 0, 'x')
    const id = afterMessageId + 1 + i
    return {
      id,
      chat_id: d.chatId,
      author_id: d.authorId,
      kind: 'text',
      text: d.text ?? '',
      reply_to: null,
      system: null,
      reactions: (d.reactions ?? []).map(([emoji, userIds]) => ({
        emoji,
        count: userIds.length,
        mine: false,
        user_ids: userIds,
      })),
      client_id: seedClientId(id),
      created_at: new Date(start + (i + 1) * 30_000).toISOString().replace('.000Z', 'Z'),
    }
  })
}

/**
 * Присутствие при старте подставного сервера: `online` или «был(а) в сети N минут назад»
 * (отсчёт от момента запуска — это не время seed, а «сейчас» в браузере); нет записи —
 * ни разу не заходил (`last_seen_at: null`). Только данные; кадры — mocks/ws/presence.ts.
 */
export const seedPresence: Record<number, { online: true } | { minutesAgo: number }> = {
  1: { online: true }, // Анна
  2: { online: true }, // Олег
  3: { minutesAgo: 5 }, // Мария
  4: { online: true }, // Дмитрий
  5: { minutesAgo: 26 * 60 }, // Екатерина — вчера
  6: { minutesAgo: 3 * 60 }, // Сергей — сегодня
  7: { minutesAgo: 20 * DAY }, // Елена — давно
  // Павел (8) ни разу не заходил
}
