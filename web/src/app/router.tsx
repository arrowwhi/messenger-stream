import { createBrowserRouter, Navigate, type RouteObject } from 'react-router'
import { AuthLayout } from './layouts/AuthLayout'
import { AppShell, type ShellRouteHandle } from './layouts/AppShell'
import { GuestLayout } from './layouts/GuestLayout'
import { RootLayout } from './layouts/RootLayout'
import { RouteError } from './RouteError'
import { RouteFallback } from './RouteFallback'
import { LoginPage } from '@/pages/auth/LoginPage'
import { RegisterPage } from '@/pages/auth/RegisterPage'
import { ChatInfoStub } from '@/pages/chats/ChatInfoStub'
import { ChatListStub } from '@/pages/chats/ChatListStub'
import { ChatPage } from '@/pages/chats/ChatPage'
import { ChatsIndexPage } from '@/pages/chats/ChatsIndexPage'
import { GuestPage } from '@/pages/guest/GuestPage'
import { NotFoundPage } from '@/pages/not-found/NotFoundPage'
import { SettingsPage } from '@/pages/settings/SettingsPage'

// Витрина компонентов — только в разработке. В сборке import.meta.env.DEV === false,
// ветка вырезается вместе с динамическим импортом, и в dist витрины нет.
const devRoutes: RouteObject[] = import.meta.env.DEV
  ? [
      {
        path: '/__ui',
        lazy: async () => ({ Component: (await import('@/pages/dev-ui/DevUiPage')).DevUiPage }),
      },
      {
        path: '/__ui/shell',
        lazy: async () => ({
          Component: (await import('@/pages/dev-ui/ShellDemoPage')).ShellDemoPage,
        }),
      },
      {
        path: '/__ui/call',
        lazy: async () => ({
          Component: (await import('@/pages/dev-ui/call/CallDemoPage')).CallDemoPage,
        }),
      },
    ]
  : []

const infoHandle: ShellRouteHandle = { aside: <ChatInfoStub /> }

// Маршруты приложения. Сервер отдаёт index.html на любой неизвестный путь,
// поэтому прямые ссылки (/chats/42, /g/<токен>) открываются и после перезагрузки.
// Защиты по входу пока нет (этап 1).
export const router = createBrowserRouter([
  {
    element: <RootLayout />,
    errorElement: <RouteError />,
    hydrateFallbackElement: <RouteFallback />,
    children: [
      {
        element: <AuthLayout />,
        children: [
          { path: '/login', element: <LoginPage /> },
          { path: '/register/:invite', element: <RegisterPage /> },
        ],
      },
      { path: '/', element: <Navigate to="/chats" replace /> },
      {
        element: <AppShell list={<ChatListStub />} />,
        children: [
          { path: '/chats', element: <ChatsIndexPage /> },
          { path: '/chats/:chatId', element: <ChatPage /> },
          { path: '/chats/:chatId/info', element: <ChatPage />, handle: infoHandle },
          { path: '/settings', element: <SettingsPage /> },
        ],
      },
      {
        element: <GuestLayout />,
        children: [{ path: '/g/:token', element: <GuestPage /> }],
      },
      ...devRoutes,
      { path: '*', element: <NotFoundPage /> },
    ],
  },
])
