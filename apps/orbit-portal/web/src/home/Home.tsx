import { useState } from 'react'
import type { Status } from '../api/client.ts'
import { useData } from '../api/data.tsx'
import { bySeverity } from '../api/model.ts'
import { retryText } from '../shell/retry.ts'
import { Link, useTitle } from '../shell/router.tsx'
import { ErrorBoundary } from '../ui/ErrorBoundary.tsx'
import { formatAge } from '../ui/format.ts'
import { Icon } from '../ui/Icon.tsx'
import { Skeleton } from '../ui/Skeleton.tsx'
import { useNow } from '../ui/useNow.ts'
import { Counters } from './Counters.tsx'
import { EnvCard } from './EnvCard.tsx'
import { headline } from './headline.ts'
import { NoApps } from './NoApps.tsx'

function Sentence() {
  const { apps, health, applications, refresh } = useData()
  const now = useNow()
  const [first, second] = applications
    ? headline(applications, health.data, retryText(health.nextAt, now))
    : apps.failed
      ? ['The applications cannot be read.', retryText(apps.nextAt, now)]
      : ['Looking at your applications.', 'This can take a few seconds.']
  return (
    <div>
      <h1 className="big">
        {first} <span>{second}</span>
      </h1>
      {health.receivedAt && (
        <p className="checked sub">
          Checked {formatAge(now - health.receivedAt)}
          <button type="button" className="round small" aria-label="Check now" onClick={refresh}>
            <Icon name="refresh" />
          </button>
        </p>
      )}
    </div>
  )
}

function Cards() {
  const { applications } = useData()
  const [pinned, setPinned] = useState<Status>()
  const [pointed, setPointed] = useState<Status>()
  if (!applications) {
    return null
  }
  if (applications.length === 0) {
    return <NoApps />
  }
  const envs = applications.flatMap((app) => app.envs).sort(bySeverity)
  // A status that no environment has any more points out nothing.
  const active = [pointed, pinned].find((status) => envs.some((env) => env.health?.status === status))
  return (
    <>
      <Counters envs={envs} pinned={pinned} onPin={setPinned} onPoint={setPointed} />
      <ul className={envs.length % 3 === 0 && envs.length % 4 !== 0 ? 'envs thirds' : 'envs'}>
        {envs.map((env, index) => (
          <EnvCard
            key={`${env.app} ${env.env}`}
            entry={env}
            index={index}
            faded={active !== undefined && env.health?.status !== active}
          />
        ))}
      </ul>
    </>
  )
}

export function Home() {
  const { apps, applications } = useData()
  useTitle('Applications - Orbit')
  return (
    <div className="enter">
      <div className="top">
        <ErrorBoundary what="The status sentence">
          <Sentence />
        </ErrorBoundary>
        {applications && applications.length > 0 && (
          <Link to="/create" className="pill solid chipd">
            <span className="chip">
              <Icon name="plus" />
            </span>
            Create application
          </Link>
        )}
      </div>
      {!applications && !apps.failed && <Skeleton className="envs" count={4} />}
      <ErrorBoundary what="The applications">
        <Cards />
      </ErrorBoundary>
    </div>
  )
}
