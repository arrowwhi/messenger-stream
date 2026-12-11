// Новый чат (B12) и создание группы (B13). Подключаются в шапке списка чатов.

export { CreateGroupDialog } from './CreateGroupDialog'
export type { CreateGroupDialogProps } from './CreateGroupDialog'
export {
  checkGroupTitle,
  GROUP_TITLE_MAX,
  groupFieldErrors,
  groupTitleMessage,
  normalizeGroupTitle,
  requestErrorText,
} from './groupTitle'
export { NewChatDialog } from './NewChatDialog'
export type { NewChatDialogProps } from './NewChatDialog'
