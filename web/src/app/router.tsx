import { createBrowserRouter, Navigate, type RouteObject } from 'react-router'
import { AuthLayout } from './layouts/AuthLayout'
import { type ShellRouteHandle } from './layouts/AppShell'
import { GuestLayout } from './layouts/GuestLayout'
import { RootLayout } from './layouts/RootLayout'
import { RequireAnonymous } from './guards/RequireAnonymous'
import { RequireAuth } from './guards/RequireAuth'
import { RouteError } from './RouteError'
import { RouteFallback } from './RouteFallback'
import { SessionGate } from './session/SessionGate'
import { CallShell } from './call/CallShell'
import { LoginPage } from '@/pages/auth/LoginPage'
import { RegisterPage } from '@/pages/auth/RegisterPage'
import { ChatInfoPage } from '@/pages/chats/ChatInfoPage'
import { ChatListStub } from '@/pages/chats/ChatListStub'
import { ChatPage } from '@/pages/chats/ChatPage'
import { ChatsIndexPage } from '@/pages/chats/ChatsIndexPage'
import { MessageNotifications, NotificationPrompt } from '@/features/message-notifications'
import { GuestPage } from '@/pages/guest/GuestPage'
import { NotFoundPage } from '@/pages/not-found/NotFoundPage'
import { SettingsPage } from '@/pages/settings/SettingsPage'
import { CALLS_ENABLED } from '@/shared/config/features'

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
      {
        path: '/__rtc',
        lazy: async () => ({ Component: (await import('@/rtc/dev/RtcDevPage')).RtcDevPage }),
      },
    ]
  : []

// Гостевая ссылка на звонок — только при включённых звонках (shared/config/features.ts).
// При выключенных /g/<токен> попадает в общий маршрут «Страница не найдена».
const guestRoutes: RouteObject[] = CALLS_ENABLED
  ? [{ element: <GuestLayout />, children: [{ path: '/g/:token', element: <GuestPage /> }] }]
  : []

const infoHandle: ShellRouteHandle = { aside: <ChatInfoPage /> }

// Маршруты приложения. Сервер отдаёт index.html на любой неизвестный путь,
// поэтому прямые ссылки (/chats/42, /g/<токен>) открываются и после перезагрузки.
//
// Охрана: SessionGate проверяет сессию один раз при старте и держит экран ожидания, пока
// статус неизвестен; RequireAnonymous пускает на вход и регистрацию только гостя,
// RequireAuth пускает в приложение только вошедшего (гостя — на /login?next=…).
// Гостевая ссылка /g/:token (при включённых звонках), витрина /__ui и 404 от сессии не зависят.
export const router = createBrowserRouter([
  {
    element: <RootLayout />,
    errorElement: <RouteError />,
    hydrateFallbackElement: <RouteFallback />,
    children: [
      {
        element: <SessionGate />,
        children: [
          {
            element: <RequireAnonymous />,
            children: [
              {
                element: <AuthLayout />,
                children: [
                  { path: '/login', element: <LoginPage /> },
                  { path: '/register/:invite', element: <RegisterPage /> },
                ],
              },
            ],
          },
          {
            element: <RequireAuth />,
            children: [
              { path: '/', element: <Navigate to="/chats" replace /> },
              {
                // Уведомления о новых сообщениях — только при входе (не на витрине /__ui).
                // CallShell — каркас со слоем звонка (при VITE_CALLS_ENABLED=1, отдельный чанк).
                element: (
                  <>
                    <MessageNotifications />
                    <CallShell list={<ChatListStub />} banner={<NotificationPrompt />} />
                  </>
                ),
                children: [
                  { path: '/chats', element: <ChatsIndexPage /> },
                  { path: '/chats/:chatId', element: <ChatPage /> },
                  { path: '/chats/:chatId/info', element: <ChatPage />, handle: infoHandle },
                  { path: '/settings', element: <SettingsPage /> },
                ],
              },
            ],
          },
        ],
      },
      ...guestRoutes,
      ...devRoutes,
      { path: '*', element: <NotFoundPage /> },
    ],
  },
])
