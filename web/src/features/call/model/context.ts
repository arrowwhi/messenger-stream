import { createContext } from 'react'
import type { CallController, IncomingCallController } from './types'

export const CallControllerContext = createContext<CallController | null>(null)
export const IncomingCallContext = createContext<IncomingCallController | null>(null)
