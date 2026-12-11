// Обёртка операции контракта в удобную функцию для экранов.
//
// `endpoint('getChat', (send) => (chatId, opts) => send({ path: { chat_id: chatId } }, opts))`
// даёт функцию, которая умеет вызывать только свою операцию, и помечает её тип именем
// операции. По этим меткам index.ts проверяет, что `api` покрывает все операции контракта.

import type { CallArgs, Op, Result } from './contract'
import { call } from './http'
import type { RequestOptions } from './http'

declare const opTag: unique symbol

/** Метка типа «эта функция вызывает операцию K». Во время выполнения её нет. */
export interface Tagged<K extends Op> {
  readonly [opTag]: K
}

export type Send<K extends Op> = (args: CallArgs<K>, opts?: RequestOptions) => Promise<Result<K>>

export function endpoint<K extends Op, F extends (...args: never[]) => unknown>(
  op: K,
  make: (send: Send<K>) => F,
): F & Tagged<K> {
  return make((args, opts) => call(op, args, opts)) as F & Tagged<K>
}

/** Операции, которые вызывают функции объекта T (рекурсивно по вложенным объектам). */
export type OpsOf<T> =
  T extends Tagged<infer K>
    ? K
    : T extends (...args: never[]) => unknown
      ? never
      : T extends object
        ? { [P in keyof T]: OpsOf<T[P]> }[keyof T]
        : never
