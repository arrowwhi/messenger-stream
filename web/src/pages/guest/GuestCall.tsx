import { CallProvider } from '@/features/call/model'
import type { GuestCallController } from '@/features/guest'
import { GuestCallPage } from '@/pages/call'

/**
 * Звонок гостя (F4–F6): экраны звонка читают контроллер гостя. Без списка чатов и без
 * действий участника чата — их скрывает снимок (`self.isGuest`, `canShareScreen: false`,
 * `guestLink: null`). Итог звонка и «Назад» с проверки микрофона ловит модель гостя.
 */
export function GuestCall({ controller }: { controller: GuestCallController }) {
  return (
    <CallProvider controller={controller}>
      <GuestCallPage />
    </CallProvider>
  )
}
