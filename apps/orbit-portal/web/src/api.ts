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

/** Whether the portal can open pull requests, as GET /api/self-service says. */
export type SelfService = 'ready' | 'not configured' | 'unavailable'

/** Fetches the self-service state. Throws if the server cannot be reached or fails. */
export async function fetchSelfService(signal: AbortSignal): Promise<SelfService> {
  const response = await fetch('/api/self-service', { signal })
  if (!response.ok) {
    throw new Error(`The server answered with status ${response.status}`)
  }
  const body: { status: SelfService } = await response.json()
  return body.status
}

/** The body of POST /api/apps. The server checks every value. */
export type NewApp = {
  name: string
  team: string
  image: string
  tag: string
  /** A number, or what was typed when it is not one: the server then says so. */
  port: number | string
  size: string
  route: boolean
}

export type FieldName = keyof NewApp

export type CreateResult =
  | { kind: 'created'; number: number; url: string }
  /** What is wrong with each field, such as "is required". */
  | { kind: 'invalid'; fields: Partial<Record<FieldName, string>> }
  /** Why no pull request was opened, with the link of an existing one. */
  | { kind: 'failed'; error: string; url?: string }

/**
 * Asks the server to open the pull request that adds an application. Throws if
 * the answer does not arrive: the pull request may then exist.
 */
export async function createApp(app: NewApp): Promise<CreateResult> {
  const response = await fetch('/api/apps', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(app),
  })
  const body = await response.json()
  if (response.status === 201) {
    return { kind: 'created', number: body.number, url: body.url }
  }
  if (body.fields) {
    return { kind: 'invalid', fields: body.fields }
  }
  if (typeof body.error !== 'string') {
    throw new Error(`The server answered with status ${response.status}`)
  }
  return { kind: 'failed', error: body.error, url: body.url }
}
