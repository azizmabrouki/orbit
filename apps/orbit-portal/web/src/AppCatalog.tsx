import { useEffect, useState } from 'react'
import { fetchApps, type App } from './api.ts'
import { AppCard } from './AppCard.tsx'

// One value instead of separate loading, error and apps values, so the page
// cannot be in two states at once.
type State = { kind: 'loading' } | { kind: 'error' } | { kind: 'loaded'; apps: App[] }

/** Loads the applications and shows them, or says why there are none to show. */
export function AppCatalog({ canPromote = false }: { canPromote?: boolean }) {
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
    <ul className="catalog">
      {state.apps.map((app) => (
        <li key={app.name}>
          <AppCard app={app} canPromote={canPromote} />
        </li>
      ))}
    </ul>
  )
}
