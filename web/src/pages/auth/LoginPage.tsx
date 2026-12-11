import { LoginForm } from '@/features/auth'
import { AuthCard } from '@/shared/ui'

/** Вход (DESIGN A1). Гостя сюда приводит страж маршрутов, вошедшего уводит отсюда. */
export function LoginPage() {
  return (
    <AuthCard title="Вход" footer="Регистрация — только по приглашению. Попросите ссылку у друзей">
      <LoginForm />
    </AuthCard>
  )
}
