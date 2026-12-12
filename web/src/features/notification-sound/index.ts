// Звук уведомлений: общий AudioContext и разблокировка автовоспроизведения, сигнал нового
// сообщения (синтез Web Audio), правило звука и выбор ведущей вкладки. Рингтон входящего
// вызова — features/call-ringtone (только в чанке звонка).

export {
  getAudioContext,
  installAudioUnlock,
  isAudioRunning,
  onAudioRunning,
  runningAudioContext,
} from './lib/audioContext'
export { shouldPlayMessageSound } from './lib/shouldPlayMessageSound'
export type { MessageSoundInput } from './lib/shouldPlayMessageSound'
export {
  FADE_OUT,
  MESSAGE_SOUND_MIN_INTERVAL_MS,
  MESSAGE_TONES,
  TONE_VOLUME,
  fadeOut,
  playMessageSound,
  playShortSignal,
  scheduleTones,
} from './lib/tone'
export type { ScheduledTone, Tone } from './lib/tone'
export {
  acquireSoundCoordinator,
  createSoundCoordinator,
  handleMessageSound,
  useIsSoundLeader,
} from './model/coordinator'
export type { ChannelLike, LocksLike, SoundCoordinator } from './model/coordinator'
export { useMessageSound } from './model/useMessageSound'
