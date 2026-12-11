import { useNavigate, useParams } from 'react-router'
import { EmptyState, IconButton } from '@/shared/ui'
import styles from './Chats.module.css'

/** Заглушка переписки /chats/:chatId (этап 2). */
export function ChatPage() {
  const { chatId = '' } = useParams()
  const navigate = useNavigate()
  return (
    <section className={styles.pane}>
      <header className={styles.header}>
        <IconButton
          icon="arrowLeft"
          label="Назад к чатам"
          className={styles.back}
          onClick={() => navigate('/chats')}
        />
        <h1 className={styles.title}>Чат {chatId}</h1>
        <IconButton
          icon="more"
          label="Информация о чате"
          onClick={() => navigate(`/chats/${encodeURIComponent(chatId)}/info`)}
        />
      </header>
      <div className={styles.body}>
        <EmptyState icon="chat" title="Сообщений пока нет" text="Переписка появится на этапе 2" />
      </div>
    </section>
  )
}
