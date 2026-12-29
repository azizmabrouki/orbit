import { useEffect, useState } from 'react'
import { fetchSelfService, type SelfService } from './api.ts'
import { AppCatalog } from './AppCatalog.tsx'
import { CreateApp } from './CreateApp.tsx'
import { useSignals } from './signals.ts'

/** The whole page. It asks once whether self-service works, for all its parts. */
export function Page() {
  const [selfService, setSelfService] = useState<SelfService | 'loading'>('loading')
  const signals = useSignals()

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

  return (
    <main>
      <h1>Applications</h1>
      <p className="intro">
        The image tags set in Git for each environment and, in the cluster, the live Argo CD
        sync and health status of each environment and how its application is doing.
      </p>
      <CreateApp selfService={selfService} />
      <AppCatalog canPromote={selfService === 'ready'} signals={signals} />
    </main>
  )
}
