import { describe, expect, it } from 'vitest'
import { ROUTES, parseServerFrame } from './frames'

describe('parseServerFrame', () => {
  it('разбирает кадр контракта и определяет маршрут', () => {
    expect(parseServerFrame('{"type":"ack","payload":{"id":"c-1"}}')).toEqual({
      ok: true,
      frame: { type: 'ack', payload: { id: 'c-1' } },
      route: 'ack',
    })
    expect(parseServerFrame('{"type":"call.ring","payload":{}}')).toMatchObject({
      ok: true,
      route: 'event',
    })
  })

  it('битый JSON, не строка и неверный конверт — ошибка, без исключений', () => {
    expect(parseServerFrame('{oops')).toEqual({ ok: false, reason: 'bad_json' })
    expect(parseServerFrame(new ArrayBuffer(2))).toEqual({ ok: false, reason: 'not_text' })
    expect(parseServerFrame('[]')).toEqual({ ok: false, reason: 'bad_shape' })
    expect(parseServerFrame('null')).toEqual({ ok: false, reason: 'bad_shape' })
    expect(parseServerFrame('{"type":"ready"}')).toEqual({ ok: false, reason: 'bad_shape' })
    expect(parseServerFrame('{"type":1,"payload":{}}')).toEqual({ ok: false, reason: 'bad_shape' })
  })

  it('неизвестный тип — unknown_type с именем типа', () => {
    expect(parseServerFrame('{"type":"chat.exploded","payload":{}}')).toEqual({
      ok: false,
      reason: 'unknown_type',
      type: 'chat.exploded',
    })
    // Свойства прототипа объекта — тоже не типы кадров.
    expect(parseServerFrame('{"type":"toString","payload":{}}')).toMatchObject({
      ok: false,
      reason: 'unknown_type',
    })
  })

  it('маршруты служебных кадров', () => {
    expect(ROUTES.ready).toBe('ready')
    expect(ROUTES.pong).toBe('pong')
    expect(ROUTES.error).toBe('error')
  })
})
