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

/** Повтор загрузки чанка после ошибки, мс. */
const RETRY_MS = 15_000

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
    const load = loadCallLayer
    if (!load) return
    let active = true
    let loading = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const attempt = () => {
      if (!active || loading) return
      loading = true
      clearTimeout(timer)
      load().then(
        (component) => {
          loading = false
          if (!active) return
          useCallEntry.setState({ loadFailed: false, retryLoad: null })
          setLayer(() => component)
        },
        (err: unknown) => {
          loading = false
          if (!active) return
          console.error('call layer failed to load', err)
          useCallEntry.setState({ loadFailed: true, retryLoad: attempt })
          timer = setTimeout(attempt, RETRY_MS)
        },
      )
    }
    attempt()
    return () => {
      active = false
      clearTimeout(timer)
      useCallEntry.setState({ loadFailed: false, retryLoad: null })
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
