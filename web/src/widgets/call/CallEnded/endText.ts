import type { CallEndReason } from '@/features/call/model'

export interface EndText {
  title: string
  text?: string
}

/** Итог звонка для участника (E10) и гостя (F6). room_full показывает отдельное окно E7. */
export function endText(reason: CallEndReason | null, guest: boolean): EndText {
  switch (reason) {
    case 'left':
      return guest
        ? { title: 'Вы вышли из звонка', text: 'Спасибо, что заглянули' }
        : { title: 'Вы вышли из звонка' }
    case 'replaced':
      return {
        title: 'Звонок продолжается на другом устройстве',
        text: 'Вы вошли в этот звонок из другой вкладки или с другого устройства',
      }
    case 'kicked':
      return { title: 'Вы больше не участник группы', text: 'Поэтому звонок для вас завершён' }
    case 'room_full':
      return { title: 'Комната заполнена', text: 'В звонке уже 5 человек. Попробуйте позже' }
    case 'error':
      return { title: 'Звонок прервался', text: 'Что-то пошло не так. Попробуйте войти снова' }
    case 'declined':
      return { title: 'Звонок отклонён' }
    case 'no_answer':
      return { title: 'Нет ответа' }
    case 'busy':
      return { title: 'Абонент занят' }
    case 'cancelled':
      return { title: 'Вызов отменён' }
    default:
      return guest
        ? { title: 'Звонок завершён', text: 'Спасибо, что заглянули' }
        : { title: 'Звонок завершён' }
  }
}
