import { useEffect, useState } from 'react'
import { fetchSelfService, type SelfService } from './api.ts'
import { CreateAppForm } from './CreateAppForm.tsx'

/** Offers the create form when the portal can use it, or says why not. */
export function CreateApp() {
  const [state, setState] = useState<SelfService | 'loading'>('loading')
  const [open, setOpen] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    fetchSelfService(controller.signal)
      .then(setState)
      .catch(() => {
        // The cleanup below aborts the request. That is not a failure to show.
        if (!controller.signal.aborted) {
          setState('unavailable')
        }
      })
    return () => controller.abort()
  }, [])

  if (state === 'loading') {
    return null
  }
  if (state !== 'ready') {
    return (
      <p className="create unready">
        {state === 'not configured'
          ? 'Applications cannot be created here: this portal has no access to GitHub configured.'
          : 'Applications cannot be created now: the portal cannot get access to GitHub. Reload the page to try again.'}
      </p>
    )
  }
  return (
    <section className="create" aria-label="Create an application">
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
        Create application
      </button>
      {/* Hidden, not removed: closing it keeps what was typed and the answer. */}
      <div hidden={!open}>
        <CreateAppForm />
      </div>
    </section>
  )
}
