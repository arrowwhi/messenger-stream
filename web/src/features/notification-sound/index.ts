// Звук уведомлений: общий AudioContext и разблокировка автовоспроизведения, сигнал нового
// сообщения (синтез Web Audio), правило звука и выбор ведущей вкладки. Рингтон входящего
// вызова — features/call-ringtone (только в чанке звонка).

export { getAudioContext, installAudioUnlock, runningAudioContext } from './lib/audioContext'
export { shouldPlayMessageSound } from './lib/shouldPlayMessageSound'
export type { MessageSoundInput } from './lib/shouldPlayMessageSound'
export { MESSAGE_TONES, TONE_VOLUME, playMessageSound, scheduleTones } from './lib/tone'
export type { Tone } from './lib/tone'
export {
  acquireSoundCoordinator,
  createSoundCoordinator,
  handleMessageSound,
  useIsSoundLeader,
} from './model/coordinator'
export type { ChannelLike, LocksLike, SoundCoordinator } from './model/coordinator'
export { useMessageSound } from './model/useMessageSound'
