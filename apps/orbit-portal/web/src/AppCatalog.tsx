import { useEffect, useState } from 'react'
import { fetchApps, type App } from './api.ts'
import { AppCard } from './AppCard.tsx'
import type { SignalsState } from './signals.ts'

// One value instead of separate loading, error and apps values, so the page
// cannot be in two states at once.
type State = { kind: 'loading' } | { kind: 'error' } | { kind: 'loaded'; apps: App[] }

/** Loads the applications and shows them, or says why there are none to show. */
export function AppCatalog({
  canPromote = false,
  signals = { status: 'loading' },
}: {
  canPromote?: boolean
  signals?: SignalsState
}) {
  const [state, setState] = useState<State>({ kind: 'loading' })
  // Counts the loads. Changing it makes the effect run again.
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    fetchApps(controller.signal)
      .then((apps) => setState({ kind: 'loaded', apps }))
      .catch(() => {
        // The cleanup below aborts the request. That is not a failure to show.
        if (!controller.signal.aborted) {
          setState({ kind: 'error' })
        }
      })
    return () => controller.abort()
  }, [attempt])

  function retry() {
    setState({ kind: 'loading' })
    setAttempt(attempt + 1)
  }

  if (state.kind === 'loading') {
    return <p role="status">Loading applications…</p>
  }

  if (state.kind === 'error') {
    return (
      <div role="alert">
        <p>Cannot load the applications.</p>
        <button type="button" onClick={retry}>
          Retry
        </button>
      </div>
    )
  }

  if (state.apps.length === 0) {
    return <p>No applications in Git yet.</p>
  }

  return (
    <>
      <SignalsNote signals={signals} />
      <ul className="catalog">
        {state.apps.map((app) => (
          <li key={app.name}>
            <AppCard
              app={app}
              canPromote={canPromote}
              signals={signals.status === 'ready' ? signals.apps[app.name] : undefined}
              grafana={signals.grafana}
            />
          </li>
        ))}
      </ul>
    </>
  )
}

/** Says once, for all the cards, how old the numbers are or why there are none. */
function SignalsNote({ signals }: { signals: SignalsState }) {
  switch (signals.status) {
    case 'loading':
      return <p className="note">Loading signals…</p>
    case 'ready':
      return (
        <p className="note">
          Signals read at <time dateTime={signals.time}>{new Date(signals.time).toLocaleTimeString()}</time>.
          Requests, errors and latency are of the last 2 minutes.
        </p>
      )
    case 'not configured':
      return <p className="note">Signals unavailable: this portal is not connected to Prometheus.</p>
    default:
      return (
        <p className="note" role="status">
          Signals unavailable: Prometheus does not answer. Trying again every 30 seconds.
        </p>
      )
  }
}
