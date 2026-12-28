import { useState } from 'react'
import type { SelfService } from './api.ts'
import { CreateAppForm } from './CreateAppForm.tsx'

/** Offers the create form when the portal can use it, or says why not. */
export function CreateApp({ selfService }: { selfService: SelfService | 'loading' }) {
  const [open, setOpen] = useState(false)

  if (selfService === 'loading') {
    return null
  }
  if (selfService !== 'ready') {
    return (
      <p className="create unready">
        {selfService === 'not configured'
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
