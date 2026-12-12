import type { CallEndReason } from '@/features/call/model'

/** Итоги вызова, после которых карточка D1 предлагает «Позвонить ещё раз». */
const RETRY_OUTCOMES: ReadonlySet<CallEndReason> = new Set(['declined', 'no_answer', 'busy'])

/** Итог личного вызова показывается карточкой D1 (а не тостом). */
export function isInviteOutcome(reason: CallEndReason | null): boolean {
  return reason !== null && RETRY_OUTCOMES.has(reason)
}
