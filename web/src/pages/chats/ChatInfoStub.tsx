import { useNavigate, useParams } from 'react-router'
import { EmptyState, IconButton } from '@/shared/ui'
import styles from './Chats.module.css'

/** Заглушка правой панели /chats/:chatId/info (этап 3). */
export function ChatInfoStub() {
  const { chatId = '' } = useParams()
  const navigate = useNavigate()
  const close = () => navigate(`/chats/${encodeURIComponent(chatId)}`)
  return (
    <section className={styles.pane} aria-label="Информация о чате">
      <header className={styles.header}>
        <IconButton icon="arrowLeft" label="Назад" className={styles.back} onClick={close} />
        <h2 className={styles.title}>Информация</h2>
        <IconButton icon="close" label="Закрыть панель" onClick={close} />
      </header>
      <div className={styles.body}>
        <EmptyState
          size="panel"
          icon="users"
          title="Участники"
          text="Список участников появится вместе с группами"
        />
      </div>
    </section>
  )
}
