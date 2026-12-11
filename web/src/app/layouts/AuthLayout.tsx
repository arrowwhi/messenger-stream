import { Outlet } from 'react-router'
import styles from './AuthLayout.module.css'

/** Экраны входа и регистрации: карточка по центру на bg/app. */
export function AuthLayout() {
  return (
    <main className={styles.page}>
      <Outlet />
    </main>
  )
}
