import { dashboardUrl, isOk, type App, type EnvSignals as Signals, type EnvStatus } from './api.ts'
import { EnvSignals } from './EnvSignals.tsx'
import { PromoteApp } from './PromoteApp.tsx'

type Props = {
  app: App
  /** Offers to give prod the tag dev has, when they differ. */
  canPromote?: boolean
  /** By environment. Absent while there are none to show. */
  signals?: Record<string, Signals>
  /** The address of Grafana, for the links to the dashboards. */
  grafana?: string
}

/**
 * Shows one application: its name, team, the image tags set in Git and, for
 * each environment, its live status from Argo CD and how it is doing.
 */
export function AppCard({ app, canPromote = false, signals, grafana }: Props) {
  return (
    <article className="card">
      <h2>{app.name}</h2>
      {app.team && <p className="team">Team {app.team}</p>}
      {app.error ? (
        <p className="problem">Cannot read this application: {app.error}</p>
      ) : (
        <Environments app={app} canPromote={canPromote} signals={signals} grafana={grafana} />
      )}
    </article>
  )
}

// Orbit has exactly two environments, dev and prod (ADR-0004).
const environments = ['dev', 'prod'] as const

function Environments({ app, canPromote, signals, grafana }: Props) {
  const { dev, prod } = app.tags
  return (
    <>
      <dl className="environments">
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
              {tag && (signals?.[env] || grafana) && (
                <dd className="details">
                  {signals?.[env] && <EnvSignals signals={signals[env]} />}
                  {grafana && (
                    <a
                      href={dashboardUrl(grafana, app.name, env)}
                      target="_blank"
                      rel="noopener noreferrer"
                      aria-label={`Open dashboard: ${app.name} ${env}`}
                    >
                      Open dashboard
                    </a>
                  )}
                </dd>
              )}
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
