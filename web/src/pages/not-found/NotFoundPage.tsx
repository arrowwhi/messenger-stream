import { useNavigate } from 'react-router'
import { Button, PageError } from '@/shared/ui'
import styles from './NotFoundPage.module.css'

/** Любой неизвестный адрес. */
export function NotFoundPage() {
  const navigate = useNavigate()
  return (
    <main className={styles.page}>
      <PageError
        title="Страница не найдена"
        text="Возможно, ссылка устарела или в ней опечатка"
        action={<Button onClick={() => navigate('/')}>На главную</Button>}
      />
    </main>
  )
}
