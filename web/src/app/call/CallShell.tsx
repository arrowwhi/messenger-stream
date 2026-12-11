import { useEffect, useState, type ComponentType } from 'react'
import { useCallEntry } from '@/features/call-entry'
import { AppShell, type AppShellProps } from '../layouts/AppShell'

type CallShellProps = Omit<AppShellProps, 'callStage' | 'callBar' | 'callFocus'>

// Слой звонка — отдельный чанк. Условие записано прямо через import.meta.env: Vite
// подставляет значение при сборке, и при VITE_CALLS_ENABLED=0 ветка с import() вырезается
// вместе с чанком — кода звонка в dist нет.
const loadCallLayer =
  import.meta.env.VITE_CALLS_ENABLED === '1'
    ? () => import('./CallLayer').then((m) => m.CallLayer)
    : null

/**
 * Каркас приложения со звонком. Слой звонка (движок, адаптер, экраны) грузится сразу
 * после входа, а не по нажатию: вход в звонок должен остаться синхронным в обработчике
 * жеста (запрос микрофона). Пока слой грузится, кнопка звонка неактивна. Слоты каркаса
 * слой отдаёт через мост `features/call-entry`, поэтому каркас и переписка не
 * перемонтируются, когда слой появляется.
 */
export function CallShell(props: CallShellProps) {
  const stage = useCallEntry((s) => s.stage)
  const bar = useCallEntry((s) => s.bar)
  const focus = useCallEntry((s) => s.focus)
  const [Layer, setLayer] = useState<ComponentType | null>(null)

  useEffect(() => {
    if (!loadCallLayer) return
    let active = true
    loadCallLayer().then(
      (component) => {
        if (active) setLayer(() => component)
      },
      (err: unknown) => console.error('call layer failed to load', err),
    )
    return () => {
      active = false
    }
  }, [])

  return (
    <>
      <AppShell
        {...props}
        callStage={stage ?? undefined}
        callBar={bar ?? undefined}
        callFocus={focus}
      />
      {Layer && <Layer />}
    </>
  )
}
