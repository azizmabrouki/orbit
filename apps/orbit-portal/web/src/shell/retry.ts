/** "Trying again in 24 s.", or nothing while a request runs. */
export function retryText(nextAt: number | undefined, now: number): string {
  return nextAt ? `Trying again in ${Math.max(0, Math.ceil((nextAt - now) / 1000))} s.` : ''
}
