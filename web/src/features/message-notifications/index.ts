// Уведомления браузера о новых сообщениях и баннер-предложение их включить (C3).
// Настройки и разрешение — features/notifications.

export {
  notificationContent,
  notificationTag,
  shouldNotify,
  truncate,
} from './lib/notificationContent'
export { MessageNotifications, useMessageNotifications } from './model/useMessageNotifications'
export { NotificationPrompt } from './ui/NotificationPrompt'
