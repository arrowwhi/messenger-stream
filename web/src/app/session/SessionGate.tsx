import { useEffect, useState } from 'react'
import { Outlet } from 'react-router'
import { isAborted } from '@/api'
import { useSessionStore } from '@/entities/session'
import { Button, Logo, PageError, Spinner } from '@/shared/ui'
import styles from './SessionGate.module.css'

/**
 * Проверка сессии перед маршрутами, которые от неё зависят (вход, регистрация, чаты,
 * настройки). Пока статус `unknown` — экран ожидания: ни форма входа, ни приложение не
 * мелькают. Гостевая ссылка, витрина и 404 сюда не входят и проверки не ждут.
 */
export function SessionGate() {
  const status = useSessionStore((s) => s.status)
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    // Статус уже известен (вошли, вышли или проверили раньше) — повторная проверка не нужна.
    if (useSessionStore.getState().status !== 'unknown') return
    const controller = new AbortController()
    // StrictMode запускает эффект дважды: первый запрос отменяется, а хранилище и так
    // применяет только последний bootstrap.
    useSessionStore
      .getState()
      .bootstrap(controller.signal)
      .catch((e: unknown) => {
        if (isAborted(e) || controller.signal.aborted) return
        setFailed(true)
      })
    return () => controller.abort()
  }, [attempt])

  if (status !== 'unknown') return <Outlet />

  if (failed) {
    return (
      <main className={styles.page}>
        <PageError
          title="Не удалось подключиться к серверу"
          text="Проверьте интернет и попробуйте ещё раз"
          action={
            <Button
              size="l"
              iconLeft="refresh"
              onClick={() => {
                setFailed(false)
                setAttempt((n) => n + 1)
              }}
            >
              Повторить
            </Button>
          }
        />
      </main>
    )
  }

  return (
    <main className={styles.page} aria-busy="true">
      <div className={styles.waiting}>
        <Logo size="l" />
        <Spinner size={32} label="Проверяем вход" className={styles.spinner} />
      </div>
    </main>
  )
}
