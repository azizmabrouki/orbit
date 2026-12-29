import { useEffect, useState } from 'react'
import { fetchSignals, type Signals } from './api.ts'

/** How often the numbers are read again while the page is visible. */
export const refreshInterval = 30_000

export type SignalsState = Signals | { status: 'loading'; grafana?: undefined }

/**
 * Reads the signals when the page opens, and again every 30 seconds while it is
 * visible. A hidden page asks for nothing, and reads them at once when it is
 * shown again.
 */
export function useSignals(): SignalsState {
  const [signals, setSignals] = useState<SignalsState>({ status: 'loading' })

  useEffect(() => {
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    let running = false

    async function load() {
      if (running || document.visibilityState === 'hidden') {
        return
      }
      running = true
      try {
        setSignals(await fetchSignals(controller.signal))
      } catch {
        // The cleanup below aborts the request. That is not a failure to show.
        if (controller.signal.aborted) {
          return
        }
        setSignals((last) => ({ status: 'unavailable', grafana: last.grafana }))
      } finally {
        running = false
      }
      // Only now, so that a slow answer never has a second request behind it.
      timer = setTimeout(load, refreshInterval)
    }

    function onVisibilityChange() {
      clearTimeout(timer)
      void load()
    }

    void load()
    document.addEventListener('visibilitychange', onVisibilityChange)
    return () => {
      controller.abort()
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', onVisibilityChange)
    }
  }, [])

  return signals
}
