import { useNotificationSettings, type NotificationPermissionState } from '@/features/notifications'
import { SettingsRow, Switch } from '@/shared/ui'

const HINT = 'Работают, пока вкладка открыта'

/** Почему переключатель неактивен; null — им можно пользоваться. */
const BLOCKED: Record<NotificationPermissionState, string | null> = {
  default: null,
  granted: null,
  denied: 'Разрешите уведомления в настройках браузера для этого сайта',
  unsupported: 'Браузер не поддерживает уведомления',
}

/**
 * Уведомления в браузере и звук (DESIGN C1). Включение при неспрошенном разрешении
 * вызывает запрос браузера; заблокированные или неподдерживаемые — переключатель
 * неактивен, рядом объяснение.
 */
export function NotificationsSettings() {
  const { permission, enabled, sound, setEnabled, setSound } = useNotificationSettings()
  const blocked = BLOCKED[permission]

  return (
    <>
      <SettingsRow
        title="Уведомления в браузере"
        description={blocked ?? HINT}
        control={
          <Switch
            label="Уведомления в браузере"
            hideLabel
            checked={enabled}
            disabled={blocked !== null}
            onChange={(next) => void setEnabled(next)}
          />
        }
      />
      <SettingsRow
        title="Звук"
        control={<Switch label="Звук" hideLabel checked={sound} onChange={setSound} />}
      />
    </>
  )
}
