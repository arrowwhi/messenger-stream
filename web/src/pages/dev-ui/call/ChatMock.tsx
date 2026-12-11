import { Avatar, CountBadge, Icon, IconButton, Logo } from '@/shared/ui'
import styles from './CallDemo.module.css'

// Заглушки списка чатов и переписки: фон для свёрнутого звонка, входа в звонок и
// входящего вызова на витрине. Настоящие экраны чатов — другая задача.

const CHATS = [
  { id: 'u1', name: 'Анна Смирнова', preview: 'Отлично, тогда в субботу в 9 у вокзала', unread: 2 },
  { id: 'g20', name: 'Поход на выходных', preview: 'Идёт звонок', unread: 0, call: true },
  { id: 'u2', name: 'Олег Ким', preview: 'печатает…', unread: 0 },
  { id: 'g21', name: 'Настолки по пятницам', preview: 'Маша: Беру «Каркассон»', unread: 5 },
  { id: 'u3', name: 'Маша Петрова', preview: 'Пропущенный звонок', unread: 1 },
]

export function ChatListMock() {
  return (
    <div className={styles.column}>
      <header className={styles.header}>
        <span className={styles.grow}>
          <Logo />
        </span>
        <IconButton icon="plus" label="Новый чат" />
      </header>
      <ul className={styles.chatList}>
        {CHATS.map((chat) => (
          <li key={chat.id} className={styles.chat} data-selected={chat.id === 'g20' || undefined}>
            <Avatar name={chat.name} colorKey={chat.id} size={48} />
            <span className={styles.chatText}>
              <span className={styles.chatName}>{chat.name}</span>
              <span className={styles.chatPreview} data-call={chat.call || undefined}>
                {chat.call && <Icon name="phone" size={16} />}
                {chat.preview}
              </span>
            </span>
            <CountBadge count={chat.unread} />
          </li>
        ))}
      </ul>
    </div>
  )
}

const MESSAGES = [
  {
    id: 1,
    author: 'Анна Смирнова',
    key: 'u1',
    text: 'Кто едет в субботу? Нужно понять, сколько палаток брать',
  },
  { id: 2, author: 'Олег Ким', key: 'u2', text: 'Я в деле! Возьму горелку и котелок' },
  { id: 3, author: null, key: 'u4', text: 'Давайте созвонимся и обсудим маршрут' },
]

export function ChatMock() {
  return (
    <div className={styles.column}>
      <header className={styles.header}>
        <Avatar name="Поход на выходных" colorKey="g20" />
        <span className={styles.titleBlock}>
          <span className={styles.title}>Поход на выходных</span>
          <span className={styles.subtitle}>5 участников</span>
        </span>
        <IconButton icon="more" label="Ещё" />
      </header>
      <div className={styles.feed}>
        {MESSAGES.map((m) => (
          <div key={m.id} className={styles.message} data-own={m.author === null || undefined}>
            {m.author && <span className={styles.messageAuthor}>{m.author}</span>}
            {m.text}
          </div>
        ))}
      </div>
      <div className={styles.composer}>Сообщение</div>
    </div>
  )
}
