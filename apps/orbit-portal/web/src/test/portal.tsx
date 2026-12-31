// What the component tests share. Only the network is faked: everything from
// the API client to the pages runs for real.
import { render } from '@testing-library/react'
import { vi } from 'vitest'
import { App } from '../App.tsx'
import type { App as Listed, EnvHealth, Health, SelfService, Signals } from '../api/client.ts'

export const fetchMock = vi.fn<typeof fetch>()

export const allReady = { git: 'ready', argocd: 'ready', prometheus: 'ready' } as const

export const healthy: EnvHealth = { status: 'healthy' }

export type Server = {
  apps: Listed[]
  health: Health
  signals: Signals
  selfService: SelfService
  /** Answers POST requests, in order. */
  posts: (() => Promise<Response>)[]
  /** The portal does not answer any more. */
  down?: boolean
}

export const shop: Listed = {
  name: 'shop',
  team: 'web',
  tags: { dev: '30aad4c', prod: '4fac383' },
  status: { dev: { sync: 'Synced', health: 'Healthy' } },
}

/** A portal with these applications, all of them healthy unless said otherwise. */
export function server(changes: Partial<Server> = {}): Server {
  const apps = changes.apps ?? [shop]
  return {
    apps,
    health: {
      sources: allReady,
      apps: Object.fromEntries(
        apps.map((app) => [
          app.name,
          { envs: Object.fromEntries(Object.keys(app.tags).map((env) => [env, healthy])) },
        ]),
      ),
    },
    signals: { status: 'ready', time: '2026-12-31T12:00:00Z', grafana: 'http://grafana.example.test', apps: {} },
    selfService: 'ready',
    posts: [],
    ...changes,
  }
}

/** Sets what the health of one application's environments is. */
export function withHealth(state: Server, app: string, envs: Record<string, EnvHealth>): Server {
  state.health.apps = { ...state.health.apps, [app]: { envs } }
  return state
}

/** Opens the portal at an address, in front of the given server. */
export function openAt(path: string, state: Server = server()) {
  fetchMock.mockReset()
  fetchMock.mockImplementation((input, init) => {
    if (state.down) {
      return Promise.reject(new TypeError('Failed to fetch'))
    }
    if (init?.method === 'POST') {
      const answer = state.posts.shift()
      return answer ? answer() : Promise.reject(new Error('unexpected POST'))
    }
    const answers: Record<string, unknown> = {
      '/api/apps': { apps: state.apps },
      '/api/status': state.health,
      '/api/signals': state.signals,
      '/api/self-service': { status: state.selfService },
    }
    return Promise.resolve(Response.json(answers[String(input)]))
  })
  vi.stubGlobal('fetch', fetchMock)
  window.history.replaceState(null, '', path)
  return render(<App />)
}

/** The POST requests sent, as address and body. */
export function posts(): [string, unknown][] {
  return fetchMock.mock.calls
    .filter(([, init]) => init?.method === 'POST')
    .map(([input, init]) => [String(input), JSON.parse(String(init!.body))])
}

export const answer = (body: unknown, status = 200) => () => Promise.resolve(Response.json(body, { status }))
