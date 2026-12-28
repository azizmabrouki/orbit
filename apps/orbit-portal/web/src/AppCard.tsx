import { isOk, type App, type EnvStatus } from './api.ts'
import { PromoteApp } from './PromoteApp.tsx'

/**
 * Shows one application: its name, team, the image tags set in Git and,
 * next to each, the environment's live status from Argo CD. When the tags
 * differ, canPromote offers to give prod the tag dev has.
 */
export function AppCard({ app, canPromote = false }: { app: App; canPromote?: boolean }) {
  return (
    <article className="card">
      <h2>{app.name}</h2>
      {app.team && <p className="team">Team {app.team}</p>}
      {app.error ? (
        <p className="problem">Cannot read this application: {app.error}</p>
      ) : (
        <Tags app={app} canPromote={canPromote} />
      )}
    </article>
  )
}

// Orbit has exactly two environments, dev and prod (ADR-0004).
const environments = ['dev', 'prod'] as const

function Tags({ app, canPromote }: { app: App; canPromote: boolean }) {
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
      {canPromote && dev && prod && dev !== prod && (
        <PromoteApp name={app.name} dev={dev} prod={prod} devStatus={app.status?.dev} />
      )}
    </>
  )
}

/** The live status of one environment, or says that it is unavailable. */
function Status({ status }: { status: EnvStatus | undefined }) {
  if (!status) {
    return <span className="status unknown">Status unavailable</span>
  }
  return (
    <span className={isOk(status) ? 'status ok' : 'status attention'}>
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
