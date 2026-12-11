import { describe, expect, it } from 'vitest'
import { mungeOpus, screenMaxBitrate } from './bitrate'

describe('битрейт экрана', () => {
  it('1,5 Мбит/с при 2–3 участниках, 800 кбит/с при 4–5', () => {
    expect(screenMaxBitrate(2)).toBe(1_500_000)
    expect(screenMaxBitrate(3)).toBe(1_500_000)
    expect(screenMaxBitrate(4)).toBe(800_000)
    expect(screenMaxBitrate(5)).toBe(800_000)
  })
})

describe('Opus в SDP', () => {
  const base = [
    'v=0',
    'm=audio 9 UDP/TLS/RTP/SAVPF 111 0',
    'a=rtpmap:111 opus/48000/2',
    'a=fmtp:111 minptime=10;useinbandfec=1',
    'a=rtpmap:0 PCMU/8000',
    'm=video 9 UDP/TLS/RTP/SAVPF 96',
    'a=rtpmap:96 VP8/90000',
    'a=fmtp:96 x-google-start-bitrate=800',
    '',
  ].join('\r\n')

  it('добавляет DTX и потолок в fmtp Opus, остальное не трогает', () => {
    const out = mungeOpus(base)
    expect(out).toContain('a=fmtp:111 minptime=10;useinbandfec=1;usedtx=1;maxaveragebitrate=32000')
    expect(out).toContain('a=fmtp:96 x-google-start-bitrate=800')
    expect(out.split('\r\n').length).toBe(base.split('\r\n').length)
  })

  it('идемпотентно', () => {
    expect(mungeOpus(mungeOpus(base))).toBe(mungeOpus(base))
  })

  it('добавляет fmtp, если его нет', () => {
    const sdp = ['m=audio 9 RTP/SAVPF 109', 'a=rtpmap:109 opus/48000/2', 'a=sendrecv'].join('\n')
    const out = mungeOpus(sdp).split('\n')
    expect(out[2]).toBe('a=fmtp:109 usedtx=1;maxaveragebitrate=32000')
  })

  it('без Opus возвращает как есть', () => {
    const sdp = 'v=0\r\nm=video 9 RTP/SAVPF 96\r\na=rtpmap:96 VP8/90000'
    expect(mungeOpus(sdp)).toBe(sdp)
  })
})
