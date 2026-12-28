/** One application, as GET /api/apps returns it. */
export type App = {
  name: string
  team: string
  /** Image tag by environment. An environment that is not configured has no key. */
  tags: Record<string, string>
  /** Why the application's files could not be read, if so. */
  error?: string
}

/** Fetches the catalogue. Throws if the server cannot be reached or fails. */
export async function fetchApps(signal: AbortSignal): Promise<App[]> {
  const response = await fetch('/api/apps', { signal })
  if (!response.ok) {
    throw new Error(`The server answered with status ${response.status}`)
  }
  const body: { apps: App[] } = await response.json()
  return body.apps
}
