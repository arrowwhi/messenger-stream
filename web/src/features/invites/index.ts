// Приглашения (C1 «Приглашения», C2 «Приглашение создано»). InvitesSection вставляется
// в настройки под заголовок «Приглашения»; CreateInviteDialog и useCreateInvite —
// для «Пока здесь только вы» в «Новом чате».

export { CreateInviteDialog } from './CreateInviteDialog'
export type { CreateInviteDialogProps } from './CreateInviteDialog'
export { inviteLink } from './inviteLink'
export { InvitesSection } from './InvitesSection'
export { createInviteErrorText, useCreateInvite } from './useCreateInvite'
export type { CreateInvite } from './useCreateInvite'
