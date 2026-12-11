import { EmptyState } from '@/shared/ui'
import styles from './Chats.module.css'

/** /chats на десктопе: чат не выбран. На мобильном здесь виден список. */
export function ChatsIndexPage() {
  return (
    <div className={styles.pane}>
      <div className={styles.body}>
        <EmptyState icon="chat" title="Выберите чат" text="или начните новый" headingLevel="h1" />
      </div>
    </div>
  )
}
