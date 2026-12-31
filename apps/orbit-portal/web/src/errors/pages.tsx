import { useData } from '../api/data.tsx'
import { mainEnv, type Application } from '../api/model.ts'
import { retryText } from '../shell/retry.ts'
import { Link, overviewPath, useTitle } from '../shell/router.tsx'
import { formatClock } from '../ui/format.ts'
import { useNow } from '../ui/useNow.ts'
import { ErrorPage } from './ErrorPage.tsx'
import { nearest } from './nearest.ts'

export function NotFound() {
  useTitle('Page not found - Orbit')
  return (
    <ErrorPage code="404" title="This page does not exist.">
      <Link to="/" className="pill solid">
        All applications
      </Link>
    </ErrorPage>
  )
}

export function UnknownApp({ name, apps }: { name: string; apps: Application[] }) {
  useTitle('Page not found - Orbit')
  const close = nearest(
    name,
    apps.map((app) => app.name),
  )
  const app = apps.find((candidate) => candidate.name === close)
  return (
    <ErrorPage code="404" title={`No application is called ${name}.`}>
      {app ? (
        <p>
          Did you mean <Link to={overviewPath(app.name, mainEnv(app))}>{app.name}</Link>?
        </p>
      ) : (
        <p>It may have been removed from Git.</p>
      )}
      <Link to="/" className="pill solid">
        All applications
      </Link>
    </ErrorPage>
  )
}

export function MissingEnv({ app, env }: { app: Application; env: string }) {
  useTitle('Page not found - Orbit')
  const other = mainEnv(app)
  return (
    <ErrorPage title={`${app.name} has no ${env} environment.`}>
      <p>It runs in {other}.</p>
      <Link to={overviewPath(app.name, other)} className="pill solid">
        Open {other}
      </Link>
    </ErrorPage>
  )
}

/** The portal never answered: there is nothing to show but that. */
export function Offline() {
  const { apps, refresh } = useData()
  const now = useNow()
  return (
    <ErrorPage code="503" title="The portal does not answer.">
      <p>Your applications keep running: they do not need the portal.</p>
      <p className="sub">{retryText(apps.nextAt, now)}</p>
      <button type="button" className="pill solid" onClick={refresh}>
        Try now
      </button>
    </ErrorPage>
  )
}

/** The portal stopped answering: the page keeps what it had and says from when. */
export function LostNote() {
  const { apps, health, lost, refresh } = useData()
  const now = useNow()
  if (!lost || !apps.receivedAt) {
    return null
  }
  return (
    <div className="banner" role="status">
      <p>
        The portal does not answer. Showing data from {formatClock(health.receivedAt ?? apps.receivedAt)}.{' '}
        <span aria-hidden="true">{retryText(health.nextAt ?? apps.nextAt, now)}</span>
      </p>
      <button type="button" className="pill small" onClick={refresh}>
        Try now
      </button>
    </div>
  )
}
