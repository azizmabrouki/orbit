/** An environment's live state, from its Argo CD Application. */
export type EnvStatus = {
  /** Argo CD sync status, such as Synced or OutOfSync. */
  sync: string
  /** Argo CD health status, such as Healthy, Progressing or Degraded. */
  health: string
  /** The Git commit the environment is synced to, if known. */
  revision?: string
}

/** Whether an environment runs what Git asks for, and runs well. */
export function isOk(status: EnvStatus): boolean {
  return status.sync === 'Synced' && status.health === 'Healthy'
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

/** How one application does in one environment. What is not known has no key. */
export type EnvSignals = {
  /** Replicas that receive traffic, of those that Git asks for. */
  ready?: number
  wanted?: number
  /** The three numbers below are only there when this is measured. */
  traffic: 'measured' | 'none' | 'no route' | 'unknown'
  requestsPerSecond?: number
  /** The share of 5xx answers, from 0 to 1. */
  errorShare?: number
  p95Seconds?: number
  /** The container nearest to its memory limit. */
  memory?: { container: string; usedBytes: number; limitBytes: number }
}

/** The signals of every application, as GET /api/signals returns them. */
export type Signals = {
  /** The address of Grafana, if the portal knows it. */
  grafana?: string
} & (
  | { status: 'not configured' | 'unavailable' }
  | {
      status: 'ready'
      /** When the numbers were read. */
      time: string
      /** By application, then by environment. */
      apps: Record<string, Record<string, EnvSignals>>
    }
)

/** Fetches the signals. Throws if the server cannot be reached or fails. */
export async function fetchSignals(signal: AbortSignal): Promise<Signals> {
  const response = await fetch('/api/signals', { signal })
  if (!response.ok) {
    throw new Error(`The server answered with status ${response.status}`)
  }
  return response.json()
}

/** The address of an application's dashboard for one environment. */
export function dashboardUrl(grafana: string, app: string, env: string): string {
  const variables = new URLSearchParams({ 'var-application': app, 'var-environment': env })
  return `${grafana}/d/orbit-application?${variables}`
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

/** The pull request is open. */
export type Opened = { kind: 'opened'; number: number; url: string }

/** Why no pull request was opened. */
export type Failed = {
  kind: 'failed'
  error: string
  /** The link of an existing pull request, if that is why. */
  url?: string
  /** The tag dev has now, if it is no longer the one that was sent. */
  tag?: string
}

export type CreateResult =
  | Opened
  | Failed
  /** What is wrong with each field, such as "is required". */
  | { kind: 'invalid'; fields: Partial<Record<FieldName, string>> }

/**
 * Asks the server to open the pull request that adds an application. Throws if
 * the answer does not arrive: the pull request may then exist.
 */
export async function createApp(app: NewApp): Promise<CreateResult> {
  const { status, body } = await post('/api/apps', app)
  return body.fields ? { kind: 'invalid', fields: body.fields } : openedOrFailed(status, body)
}

/**
 * Asks the server to open the pull request that gives prod the tag dev has.
 * tag is the one the user saw: the server refuses if dev has another by now.
 * Throws as createApp does.
 */
export async function promoteApp(name: string, tag: string): Promise<Opened | Failed> {
  const { status, body } = await post(`/api/apps/${encodeURIComponent(name)}/promote`, { tag })
  if (body.fields) {
    const errors = Object.entries(body.fields).map(([field, error]) => `the ${field} ${error}`)
    return { kind: 'failed', error: errors.join('; ') }
  }
  return openedOrFailed(status, body)
}

async function post(url: string, body: unknown) {
  const response = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  return { status: response.status, body: await response.json() }
}

function openedOrFailed(status: number, body: Awaited<ReturnType<typeof post>>['body']): Opened | Failed {
  if (status === 201) {
    return { kind: 'opened', number: body.number, url: body.url }
  }
  if (typeof body.error !== 'string') {
    throw new Error(`The server answered with status ${status}`)
  }
  return { kind: 'failed', error: body.error, url: body.url, tag: body.tag }
}

/** The status the server gives an environment. It alone decides what needs attention. */
export type Status = 'unknown' | 'problem' | 'warning' | 'deploying' | 'healthy'

/** A code for why an environment has its status, with the numbers that belong to it. */
export type Reason = {
  code:
    | 'argo cd unreadable'
    | 'no application'
    | 'argo cd unknown'
    | 'degraded'
    | 'missing'
    | 'replicas'
    | 'errors'
    | 'out of sync'
    | 'suspended'
    | 'memory'
    | 'progressing'
  ready?: number
  wanted?: number
  errorShare?: number
  memory?: { container: string; usedBytes: number; limitBytes: number }
}

export type EnvHealth = {
  status: Status
  reasons?: Reason[]
  /** The rules whose numbers are not known. The status says nothing about them. */
  unchecked?: ('replicas' | 'errors' | 'memory')[]
}

export type AppHealth = {
  /** Why the application's files could not be read. It never counts as healthy then. */
  error?: string
  envs: Record<string, EnvHealth>
}

export type SourceState = 'ready' | 'not configured' | 'unavailable'

/** GET /api/status. */
export type Health = {
  sources: { git: SourceState; argocd: SourceState; prometheus: SourceState }
  /** Absent if Git cannot be read. */
  apps?: Record<string, AppHealth>
}

export async function fetchStatus(signal: AbortSignal): Promise<Health> {
  const response = await fetch('/api/status', { signal })
  if (!response.ok) {
    throw new Error(`The server answered with status ${response.status}`)
  }
  return response.json()
}
