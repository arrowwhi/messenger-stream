import { AuthCard, EmptyState } from '@/shared/ui'

/** Заглушка входа (этап 1). */
export function LoginPage() {
  return (
    <AuthCard title="Вход" footer="Регистрация — только по приглашению. Попросите ссылку у друзей">
      <EmptyState size="panel" icon="logOut" title="Скоро" text="Вход появится на этапе 1" />
    </AuthCard>
  )
}
