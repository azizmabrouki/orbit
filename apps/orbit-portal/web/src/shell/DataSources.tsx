import type { SourceState } from '../api/client.ts'
import { useData } from '../api/data.tsx'
import { Icon } from '../ui/Icon.tsx'

const sources = [
  { key: 'git', name: 'Git', use: 'The applications and their image tags' },
  { key: 'argocd', name: 'Argo CD', use: 'What runs, and whether it matches Git' },
  { key: 'prometheus', name: 'Prometheus', use: 'Traffic, errors and memory' },
] as const

const states: Record<SourceState, string> = {
  ready: 'Answers',
  unavailable: 'No answer',
  'not configured': 'Not set up',
}

/** The state of the data sources in a few words, for the menu. */
export function useSourceSummary(): string {
  const { health, lost } = useData()
  if (lost) {
    return 'No connection'
  }
  if (!health.data) {
    return 'Connecting'
  }
  const all = Object.values(health.data.sources)
  const down = all.filter((state) => state === 'unavailable').length
  const off = all.filter((state) => state === 'not configured').length
  if (down > 0) {
    return `${down} ${down === 1 ? 'source' : 'sources'} down`
  }
  return off > 0 ? `${off} ${off === 1 ? 'source' : 'sources'} not set up` : 'All connected'
}

export function DataSources() {
  const { health, lost } = useData()
  return (
    <>
      <ul className="group">
        {sources.map((source) => {
          const state = lost ? undefined : health.data?.sources[source.key]
          return (
            <li key={source.key}>
              <span>
                <strong>{source.name}</strong>
                <span className="sub">{source.use}</span>
              </span>
              <span className="answer">
                <Icon name={state === 'ready' ? 'healthy' : 'unknown'} />
                {state ? states[state] : lost ? 'No connection' : 'Connecting'}
              </span>
            </li>
          )
        })}
      </ul>
      <p className="sub">For Git and Argo CD, “Answers” means that the portal can read them, not that the data is fresh.</p>
      <p className="sub">Asked every 30 seconds.</p>
    </>
  )
}
