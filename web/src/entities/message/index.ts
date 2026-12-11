// Сообщения открытого чата: стор окна истории и неотправленных, строки ленты, форматы дат.

export {
  getConversation,
  PAGE_SIZE,
  useConversationStore,
  usePendingMessages,
} from './model/conversationStore'
export type {
  ConversationActions,
  ConversationState,
  JumpResult,
  OpenParams,
} from './model/conversationStore'
export type { ConversationStatus, EdgeStatus, PendingMessage, PendingStatus } from './model/types'
export { buildFeed, SERIES_GAP_MS } from './lib/buildFeed'
export type { BuildFeedOptions, DeliveryStatus, FeedMessage, FeedRow } from './lib/buildFeed'
export { dayKey, formatDayLabel, formatMessageTime } from './lib/formatDate'
export {
  isMine,
  myReaction,
  REACTION_EMOJIS,
  reactionChipLabel,
  toggleReaction,
  withMyReaction,
} from './lib/reactions'
export type { Emoji, Reaction, ReactionToggle } from './lib/reactions'
