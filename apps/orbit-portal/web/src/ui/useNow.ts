import { useEffect, useState } from 'react'

/** The time, again every second, for "23 seconds ago" and "in 20 s". */
export function useNow(): number {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [])
  return now
}
