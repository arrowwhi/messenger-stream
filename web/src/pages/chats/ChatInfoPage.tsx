import { useNavigate, useParams } from 'react-router'
import { ChatDetails } from '@/features/chat-members'
import { Button, EmptyState, IconButton } from '@/shared/ui'
import styles from './ChatInfo.module.css'

/** Правая панель /chats/:chatId/info: сведения о чате (B14, B15; у личного — собеседник). */
export function ChatInfoPage() {
  const { chatId = '' } = useParams()
  const navigate = useNavigate()
  const id = Number(chatId)
  const valid = Number.isInteger(id) && id > 0
  const close = () => navigate(`/chats/${encodeURIComponent(chatId)}`)
  return (
    <section className={styles.pane} aria-label="Информация о чате">
      <header className={styles.header}>
        <IconButton icon="arrowLeft" label="Назад" className={styles.back} onClick={close} />
        <h2 className={styles.title}>Информация</h2>
        <IconButton icon="close" label="Закрыть панель" className={styles.close} onClick={close} />
      </header>
      <div className={styles.body}>
        {valid ? (
          <ChatDetails key={id} chatId={id} />
        ) : (
          <EmptyState
            size="panel"
            icon="chat"
            title="Чат недоступен"
            action={
              <Button variant="secondary" onClick={() => navigate('/chats')}>
                К чатам
              </Button>
            }
          />
        )}
      </div>
    </section>
  )
}
