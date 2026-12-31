import type { App, EnvHealth, EnvSignals, Health, Signals, Status } from './client.ts'

/** One application in one environment, from the three answers together. */
export type Env = {
  app: string
  team: string
  /** Absent only for an application whose files name no environment. */
  env?: string
  tag?: string
  /** Absent while /api/status has not answered yet. */
  health?: EnvHealth
  signals?: EnvSignals
  /** Why the application's files could not be read, if so. */
  error?: string
}

export type Application = {
  name: string
  team: string
  tags: Record<string, string>
  error?: string
  envs: Env[]
}

const severity: Record<Status, number> = { problem: 0, warning: 1, unknown: 2, deploying: 3, healthy: 4 }

const envOrder = ['dev', 'prod']

function rank(env: string): number {
  const index = envOrder.indexOf(env)
  return index === -1 ? envOrder.length : index
}

export function applications(apps: App[], health?: Health, signals?: Signals): Application[] {
  return apps.map((app) => {
    const known = health?.apps?.[app.name]
    const error = app.error ?? known?.error
    const names = [...new Set([...Object.keys(app.tags), ...Object.keys(known?.envs ?? {})])].sort(
      (a, b) => rank(a) - rank(b) || a.localeCompare(b),
    )
    const envs: Env[] = names.map((env) => {
      let judged = known?.envs[env]
      // An application that cannot be read is never counted as healthy.
      if (error && judged?.status === 'healthy') {
        judged = { ...judged, status: 'unknown' }
      }
      return {
        app: app.name,
        team: app.team,
        env,
        tag: app.tags[env],
        health: judged,
        signals: signals?.status === 'ready' ? signals.apps[app.name]?.[env] : undefined,
        error,
      }
    })
    if (error && envs.length === 0) {
      envs.push({ app: app.name, team: app.team, error, health: { status: 'unknown' } })
    }
    return { name: app.name, team: app.team, tags: app.tags, error, envs }
  })
}

/** The status that stands for all of them: the most serious one. */
export function worstStatus(envs: Env[]): Status | undefined {
  return envs
    .flatMap((env) => (env.health ? [env.health.status] : []))
    .sort((a, b) => severity[a] - severity[b])[0]
}

/** The most serious first, then by name. */
export function bySeverity(a: Env, b: Env): number {
  const of = (env: Env) => (env.health ? severity[env.health.status] : severity.healthy)
  return of(a) - of(b) || a.app.localeCompare(b.app) || rank(a.env ?? '') - rank(b.env ?? '')
}

/** The environment that an application's name opens. */
export function mainEnv(app: Application): string {
  return app.envs.some((env) => env.env === 'prod') ? 'prod' : 'dev'
}
