import { useNavigate } from 'react-router'
import { EmptyState, IconButton, Logo } from '@/shared/ui'
import styles from './Chats.module.css'

/** Заглушка левой колонки: шапка списка и пустой список чатов (этап 2). */
export function ChatListStub() {
  const navigate = useNavigate()
  return (
    <div className={styles.pane}>
      <header className={styles.header}>
        <span className={styles.title}>
          <Logo />
        </span>
        <IconButton icon="plus" label="Новый чат" disabled />
        <IconButton icon="settings" label="Настройки" onClick={() => navigate('/settings')} />
      </header>
      <div className={styles.body}>
        <EmptyState
          size="panel"
          icon="chat"
          title="Пока нет чатов"
          text="Напишите кому-нибудь из друзей или соберите группу"
        />
      </div>
    </div>
  )
}
