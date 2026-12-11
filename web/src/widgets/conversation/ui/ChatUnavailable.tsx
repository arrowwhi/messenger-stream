import { useNavigate } from 'react-router'
import { Button, EmptyState } from '@/shared/ui'
import styles from './Conversation.module.css'

/** Чат не найден, нас удалили из группы или в адресе неверный id. */
export function ChatUnavailable() {
  const navigate = useNavigate()
  return (
    <section className={styles.pane}>
      <div className={styles.center}>
        <EmptyState
          icon="warning"
          title="Чат недоступен"
          text="Возможно, вас удалили из группы"
          headingLevel="h1"
          action={
            <Button variant="secondary" onClick={() => navigate('/chats')}>
              К списку чатов
            </Button>
          }
        />
      </div>
    </section>
  )
}
