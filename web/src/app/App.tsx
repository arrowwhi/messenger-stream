import { useEffect } from 'react'
import { RouterProvider } from 'react-router'
import { router } from './router'
import { startSessionEffects } from './session/sessionEffects'

export function App() {
  // Побочные эффекты сессии (WebSocket, тост «Сессия истекла») — одна подписка на приложение.
  useEffect(() => startSessionEffects(), [])
  return <RouterProvider router={router} />
}
