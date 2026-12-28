import type { App } from './api.ts'

/** Shows one application: its name, team, and the image tags set in Git. */
export function AppCard({ app }: { app: App }) {
  return (
    <article className="card">
      <h2>{app.name}</h2>
      {app.team && <p className="team">Team {app.team}</p>}
      {app.error ? (
        <p className="problem">Cannot read this application: {app.error}</p>
      ) : (
        <Tags dev={app.tags.dev} prod={app.tags.prod} />
      )}
    </article>
  )
}

// Orbit has exactly two environments, dev and prod (ADR-0004).
function Tags({ dev, prod }: { dev: string | undefined; prod: string | undefined }) {
  return (
    <>
      <dl>
        <div>
          <dt>dev</dt>
          <dd>{dev ? <code>{dev}</code> : 'Not configured'}</dd>
        </div>
        <div>
          <dt>prod</dt>
          <dd>{prod ? <code>{prod}</code> : 'Not configured'}</dd>
        </div>
      </dl>
      {dev && prod && (
        <p>{dev === prod ? 'Same tag in dev and prod' : 'Different tags in dev and prod'}</p>
      )}
    </>
  )
}
