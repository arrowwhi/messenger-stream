import { createBrowserRouter, RouterProvider } from 'react-router'
import { StubPage } from '../pages/stub/StubPage'

// Маршруты приложения. Сервер отдаёт index.html на любой неизвестный путь,
// поэтому прямые ссылки (/chats/42, /g/<токен>) открываются и после перезагрузки.
// Этап 1: /login, /register/:invite; этап 2: /chats, /chats/:id; этап 7: /g/:token.
const router = createBrowserRouter([{ path: '*', element: <StubPage /> }])

export function App() {
  return <RouterProvider router={router} />
}
