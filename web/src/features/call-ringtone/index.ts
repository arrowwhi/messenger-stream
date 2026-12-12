// Рингтон входящего личного вызова. Импортирует только app/call/CallSurface.tsx (чанк
// звонка): при VITE_CALLS_ENABLED=0 в основной бандл не попадает (callChunk.test.ts).

export { RING_PERIOD_MS, RING_TONES, playCallWaitingSignal, startRingtone } from './lib/ringtone'
export { useRingtone } from './model/useRingtone'
export type { RingingCall, RingtoneOptions } from './model/useRingtone'
