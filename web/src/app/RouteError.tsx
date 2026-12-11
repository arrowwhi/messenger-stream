import { isRouteErrorResponse, useRouteError } from 'react-router'
import { Button, PageError } from '@/shared/ui'
import styles from './RouteError.module.css'

/** Ошибка при отрисовке маршрута: вместо белого экрана — «Повторить». */
export function RouteError() {
  const error = useRouteError()
  const notFound = isRouteErrorResponse(error) && error.status === 404
  return (
    <main className={styles.page}>
      <PageError
        title={notFound ? 'Страница не найдена' : 'Что-то пошло не так'}
        text="Попробуйте обновить страницу. Если ошибка повторяется — напишите тому, кто вас пригласил."
        action={<Button onClick={() => window.location.reload()}>Обновить</Button>}
      />
    </main>
  )
}
