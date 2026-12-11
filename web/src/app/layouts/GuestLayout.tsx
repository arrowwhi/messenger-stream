import { Outlet } from 'react-router'
import styles from './GuestLayout.module.css'

/** Гость по ссылке на звонок: без списка чатов, звонок на всю ширину. */
export function GuestLayout() {
  return (
    <main className={styles.page}>
      <Outlet />
    </main>
  )
}
