/** An environment's live state, from its Argo CD Application. */
export type EnvStatus = {
  /** Argo CD sync status, such as Synced or OutOfSync. */
  sync: string
  /** Argo CD health status, such as Healthy, Progressing or Degraded. */
  health: string
  /** The Git commit the environment is synced to, if known. */
  revision?: string
}

/** One application, as GET /api/apps returns it. */
export type App = {
  name: string
  team: string
  /** Image tag by environment. An environment that is not configured has no key. */
  tags: Record<string, string>
  /** Why the application's files could not be read, if so. */
  error?: string
  /**
   * Live status by environment. Absent outside the cluster or when the
   * status cannot be read; an environment without an entry has none.
   */
  status?: Record<string, EnvStatus>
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
