import { dashboardUrl } from '../api/client.ts'
import { useData } from '../api/data.tsx'
import type { Application, Env } from '../api/model.ts'
import { MissingEnv, UnknownApp } from '../errors/pages.tsx'
import { retryText } from '../shell/retry.ts'
import { Link, overviewPath, promotePath, useTitle } from '../shell/router.tsx'
import { lookOf } from '../ui/appLook.ts'
import { CopyButton } from '../ui/CopyButton.tsx'
import { ErrorBoundary } from '../ui/ErrorBoundary.tsx'
import { Icon } from '../ui/Icon.tsx'
import { Ring } from '../ui/Ring.tsx'
import { Skeleton } from '../ui/Skeleton.tsx'
import { StatusTag } from '../ui/StatusTag.tsx'
import { Tip } from '../ui/Tip.tsx'
import { useNow } from '../ui/useNow.ts'
import { findings } from '../ui/words.ts'
import { Waves } from '../home/EnvCard.tsx'
import { Numbers } from './Numbers.tsx'

/** Why this application cannot be promoted now, if it cannot. */
export function promotionBlocked(app: Application, selfService: string): string | undefined {
  if (app.tags.prod === undefined) {
    return `${app.name} has no prod environment.`
  }
  if (app.tags.dev === undefined) {
    return `${app.name} has no dev environment.`
  }
  if (app.tags.dev === app.tags.prod) {
    return 'dev and prod have the same tag.'
  }
  if (selfService === 'not configured') {
    return 'This portal has no access to GitHub configured.'
  }
  if (selfService === 'unavailable') {
    return 'The portal cannot get access to GitHub.'
  }
  if (selfService === 'loading') {
    return 'Checking whether the portal can open pull requests.'
  }
}

function Header({ app, entry }: { app: Application; entry: Env }) {
  const { selfService } = useData()
  const blocked = promotionBlocked(app, selfService)
  const share =
    entry.signals?.ready !== undefined && entry.signals.wanted
      ? entry.signals.ready / entry.signals.wanted
      : undefined
  return (
    <header className="id">
      <span className="ico xl">
        <Ring share={share}>
          <Icon name={lookOf(app.name).icon} />
        </Ring>
      </span>
      <div>
        <h1>{app.name}</h1>
        <p className="sub">
          Team {app.team || 'unknown'}
          {entry.tag && (
            <>
              {' '}
              · <code>{entry.tag.slice(0, 7)}</code>
              <CopyButton tag={entry.tag} />
            </>
          )}
        </p>
      </div>
      <div className="acts">
        {entry.signals?.traffic === 'no route' && <span className="tag">No route</span>}
        {blocked ? (
          <Tip content={blocked}>
            {(describedBy) => (
              <button type="button" className="pill solid" aria-disabled="true" aria-describedby={describedBy}>
                Promote to prod
              </button>
            )}
          </Tip>
        ) : (
          <Link to={promotePath(app.name)} className="pill solid chipd fwd">
            <span className="chip">
              <Icon name="up" />
            </span>
            Promote to prod
          </Link>
        )}
      </div>
    </header>
  )
}

function StatusCard({ entry }: { entry: Env }) {
  const { health } = useData()
  const now = useNow()
  const status = entry.health?.status
  const down = health.data?.sources.prometheus === 'unavailable'
  const sentences = findings(entry)
  return (
    <section className={`hero ${lookOf(entry.app).gradient}`} data-status={status} aria-label="Status">
      <Waves status={status} />
      <StatusTag health={entry.health} />
      <h2>{sentences[0]}</h2>
      {sentences.length > 1 && <p>{sentences.slice(1).join(' ')}</p>}
      {entry.health?.unchecked?.length ? (
        <p>
          {down
            ? `Prometheus does not answer: traffic, errors and memory are unknown. ${retryText(health.nextAt, now)}`
            : 'Some numbers could not be read.'}
        </p>
      ) : null}
    </section>
  )
}

function GoDeeper({ entry }: { entry: Env }) {
  const { grafana } = useData()
  if (!grafana || !entry.env) {
    return null
  }
  return (
    <section className="card">
      <h2>Go deeper</h2>
      <ul className="group">
        <li>
          <a href={dashboardUrl(grafana, entry.app, entry.env)} target="_blank" rel="noopener noreferrer">
            Open in Grafana
          </a>
          <span className="sub">Charts of requests, errors, response time and memory</span>
        </li>
      </ul>
    </section>
  )
}

function Overview({ app, env }: { app: Application; env: string }) {
  const entry = app.envs.find((candidate) => candidate.env === env)!
  const prod = app.envs.some((candidate) => candidate.env === 'prod')
  return (
    <div className="enter">
      <Header app={app} entry={entry} />
      <div className="bar">
        <nav className="seg" aria-label="Environment">
          {app.envs.map(
            (candidate) =>
              candidate.env && (
                <Link
                  key={candidate.env}
                  to={overviewPath(app.name, candidate.env)}
                  aria-current={candidate.env === env ? 'true' : undefined}
                >
                  {candidate.env}
                </Link>
              ),
          )}
        </nav>
        <nav className="seg" aria-label="Views">
          <Link to={overviewPath(app.name, env)} aria-current="page">
            Overview
          </Link>
        </nav>
      </div>
      {!prod && (
        <p className="sub">
          {app.name} has no prod environment. To add one, add prod to the application's files in Git.
        </p>
      )}
      <div className="stack">
        <ErrorBoundary what="The status card">
          <StatusCard entry={entry} />
        </ErrorBoundary>
        <ErrorBoundary what="The numbers">
          <Numbers entry={entry} />
        </ErrorBoundary>
        <ErrorBoundary what="The links">
          <GoDeeper entry={entry} />
        </ErrorBoundary>
      </div>
    </div>
  )
}

export function AppPage({ name, env }: { name: string; env: 'dev' | 'prod' }) {
  const { apps, applications } = useData()
  useTitle(`${name} ${env}, Overview - Orbit`)
  if (!applications) {
    return apps.failed ? <h1>The applications cannot be read.</h1> : <Skeleton className="page" count={3} />
  }
  const app = applications.find((candidate) => candidate.name === name)
  if (!app) {
    return <UnknownApp name={name} apps={applications} />
  }
  if (!app.envs.some((candidate) => candidate.env === env)) {
    // An application whose files cannot be read may name no environment.
    return app.error ? (
      <>
        <h1>{app.name} cannot be read.</h1>
        <p>{app.error}</p>
      </>
    ) : (
      <MissingEnv app={app} env={env} />
    )
  }
  return <Overview app={app} env={env} />
}
