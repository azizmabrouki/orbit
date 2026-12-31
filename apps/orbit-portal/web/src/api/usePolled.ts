import { useCallback, useEffect, useRef, useState } from 'react'

/** How long after an answer the next request starts. */
export const refreshInterval = 30_000

/** The last good answer of one request, kept while later ones fail. */
export type Polled<T> = {
  data?: T
  /** When data arrived, in milliseconds since 1970. */
  receivedAt?: number
  /** The last request failed. */
  failed: boolean
  /** A request is running. */
  pending: boolean
  /** When the next request is due. Absent while one runs or the page is hidden. */
  nextAt?: number
  /** Asks again now. Does nothing while a request runs. */
  refresh: () => void
}

type State<T> = Omit<Polled<T>, 'refresh'>

/**
 * Runs request at once and again refreshInterval after each answer, only
 * while the page is visible. Requests never overlap. request must not change
 * between renders.
 */
export function usePolled<T>(request: (signal: AbortSignal) => Promise<T>): Polled<T> {
  const [state, setState] = useState<State<T>>({ failed: false, pending: true })
  const run = useRef<() => void>(() => {})

  useEffect(() => {
    const controller = new AbortController()
    let timer: number | undefined
    let running = false

    async function load() {
      window.clearTimeout(timer)
      if (running) {
        return
      }
      running = true
      setState((last) => ({ ...last, pending: true, nextAt: undefined }))
      let answer: { data: T } | undefined
      try {
        answer = { data: await request(controller.signal) }
      } catch {
        // The state says that it failed; there is nothing else to do with why.
      }
      running = false
      if (controller.signal.aborted) {
        return
      }
      const visible = document.visibilityState === 'visible'
      const nextAt = visible ? Date.now() + refreshInterval : undefined
      setState((last) =>
        answer
          ? { data: answer.data, receivedAt: Date.now(), failed: false, pending: false, nextAt }
          : { ...last, failed: true, pending: false, nextAt },
      )
      if (visible) {
        timer = window.setTimeout(load, refreshInterval)
      }
    }

    function onVisibilityChange() {
      window.clearTimeout(timer)
      if (document.visibilityState === 'visible') {
        void load()
      }
    }

    run.current = () => void load()
    void load()
    document.addEventListener('visibilitychange', onVisibilityChange)
    return () => {
      controller.abort()
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', onVisibilityChange)
    }
  }, [request])

  const refresh = useCallback(() => run.current(), [])
  return { ...state, refresh }
}
