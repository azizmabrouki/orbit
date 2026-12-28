import type { App, EnvStatus } from './api.ts'

/**
 * Shows one application: its name, team, the image tags set in Git and,
 * next to each, the environment's live status from Argo CD.
 */
export function AppCard({ app }: { app: App }) {
  return (
    <article className="card">
      <h2>{app.name}</h2>
      {app.team && <p className="team">Team {app.team}</p>}
      {app.error ? (
        <p className="problem">Cannot read this application: {app.error}</p>
      ) : (
        <Tags app={app} />
      )}
    </article>
  )
}

// Orbit has exactly two environments, dev and prod (ADR-0004).
const environments = ['dev', 'prod'] as const

function Tags({ app }: { app: App }) {
  const { dev, prod } = app.tags
  return (
    <>
      <dl>
        {environments.map((env) => {
          const tag = app.tags[env]
          return (
            <div key={env}>
              <dt>{env}</dt>
              <dd>
                {tag ? (
                  <>
                    <code>{tag}</code>
                    <Status status={app.status?.[env]} />
                  </>
                ) : (
                  'Not configured'
                )}
              </dd>
            </div>
          )
        })}
      </dl>
      {dev && prod && (
        <p>{dev === prod ? 'Same tag in dev and prod' : 'Different tags in dev and prod'}</p>
      )}
    </>
  )
}

/** The live status of one environment, or says that it is unavailable. */
function Status({ status }: { status: EnvStatus | undefined }) {
  if (!status) {
    return <span className="status unknown">Status unavailable</span>
  }
  const ok = status.sync === 'Synced' && status.health === 'Healthy'
  return (
    <span className={ok ? 'status ok' : 'status attention'}>
      {status.sync || 'Unknown'} · {status.health || 'Unknown'}
      {status.revision && (
        <>
          {' at '}
          <code title={status.revision}>{status.revision.slice(0, 7)}</code>
        </>
      )}
    </span>
  )
}
