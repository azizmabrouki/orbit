import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { fetchApps, fetchSelfService, fetchSignals, fetchStatus, type App, type Health, type SelfService, type Signals } from './client.ts'
import { applications, type Application } from './model.ts'
import { usePolled, type Polled } from './usePolled.ts'

export type Data = {
  apps: Polled<App[]>
  health: Polled<Health>
  signals: Polled<Signals>
  /** Absent until the list of applications has answered once. */
  applications?: Application[]
  grafana?: string
  /** Whether the portal can open pull requests. */
  selfService: SelfService | 'loading'
  /** The portal itself does not answer. */
  lost: boolean
  refresh: () => void
}

const Context = createContext<Data | undefined>(undefined)

export function useData(): Data {
  const data = useContext(Context)
  if (!data) {
    throw new Error('useData needs a DataProvider')
  }
  return data
}

/** Loads what the pages show, once for all of them. Each answer arrives on its own. */
export function DataProvider({ children }: { children: ReactNode }) {
  const apps = usePolled(fetchApps)
  const health = usePolled(fetchStatus)
  const signals = usePolled(fetchSignals)

  const [selfService, setSelfService] = useState<SelfService | 'loading'>('loading')
  // Asked once per page load, for all pages.
  useEffect(() => {
    const controller = new AbortController()
    fetchSelfService(controller.signal)
      .then(setSelfService)
      .catch(() => {
        // The cleanup below aborts the request. That is not a failure to show.
        if (!controller.signal.aborted) {
          setSelfService('unavailable')
        }
      })
    return () => controller.abort()
  }, [])

  const lost = apps.failed && health.failed
  // Numbers that could not be asked for again are dropped, unless nothing
  // answers: then the whole page shows what it had, and says from when.
  const measured = signals.failed && !lost ? undefined : signals.data
  const list = useMemo(
    () => (apps.data ? applications(apps.data, health.data, measured) : undefined),
    [apps.data, health.data, measured],
  )

  const value: Data = {
    apps,
    health,
    signals,
    applications: list,
    grafana: signals.data?.grafana,
    selfService,
    lost,
    refresh: () => {
      apps.refresh()
      health.refresh()
      signals.refresh()
    },
  }
  return <Context value={value}>{children}</Context>
}
