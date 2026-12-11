import { Outlet } from 'react-router'
import { ToastViewport } from '@/shared/ui'

/** Корень всех маршрутов: страница и общий слот тостов. */
export function RootLayout() {
  return (
    <>
      <Outlet />
      <ToastViewport />
    </>
  )
}
