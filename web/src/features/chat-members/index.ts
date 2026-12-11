// Сведения о чате и участники группы (B14–B17): экран сведений, добавление, удаление,
// передача группы, выход. Состояние участников — membersStore; стык с хранилищем чатов
// и событиями Ф4 — только chatSync.

export { AddMembersDialog } from './AddMembersDialog'
export type { AddMembersDialogProps } from './AddMembersDialog'
export { ChatDetails } from './ChatDetails'
export { loadMembers, resetMembers, useChatMembers } from './membersStore'
export type { MembersStatus } from './membersStore'
