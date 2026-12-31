import { useEffect, useRef, useState } from 'react'
import { isOk, promoteApp, type EnvStatus, type Failed, type Opened } from '../api/client.ts'
import { useData } from '../api/data.tsx'
import type { Application } from '../api/model.ts'
import { promotionBlocked } from '../app/AppPage.tsx'
import { MissingEnv, UnknownApp } from '../errors/pages.tsx'
import { Link, navigate, overviewPath, useTitle } from '../shell/router.tsx'
import { ErrorBoundary } from '../ui/ErrorBoundary.tsx'
import { Skeleton } from '../ui/Skeleton.tsx'
import { Problem } from './Problem.tsx'

// One value, so it cannot be sending and showing an answer at once.
type State = { kind: 'confirming' } | { kind: 'sending' } | { kind: 'no answer' } | Opened | Failed

/**
 * Asks for the pull request that gives prod the tag dev has. The page shows
 * what will change, and sends nothing until that is confirmed.
 */
function Promotion({ app }: { app: Application }) {
  const { apps, selfService } = useData()
  const [state, setState] = useState<State>({ kind: 'confirming' })
  // The tag dev had when the page opened, and a newer one the server named.
  const [first] = useState(app.tags.dev)
  const [answered, setAnswered] = useState<string>()
  const outcome = useRef<HTMLDivElement>(null)

  useEffect(() => {
    outcome.current?.focus()
  }, [state])

  const tag = answered ?? app.tags.dev ?? ''
  const prod = app.tags.prod ?? ''
  const back = overviewPath(app.name, 'prod')

  if (state.kind === 'opened') {
    return (
      <div className="card outcome" ref={outcome} tabIndex={-1} role="status">
        <p>
          <a href={state.url}>Pull request #{state.number}</a> to promote {app.name} is open.
        </p>
        <p>
          Its checks run now. Once they pass and a person merges it, Argo CD deploys{' '}
          <code>{tag}</code> to prod within about 3 minutes.
        </p>
        <Link to={back} className="pill">
          Back to {app.name}
        </Link>
      </div>
    )
  }

  const blocked = promotionBlocked(app, selfService)
  if (blocked && state.kind === 'confirming') {
    return (
      <div className="card">
        <p>{blocked}</p>
        <Link to={overviewPath(app.name, app.tags.prod === undefined ? 'dev' : 'prod')} className="pill">
          Back to {app.name}
        </Link>
      </div>
    )
  }

  async function send() {
    setState({ kind: 'sending' })
    try {
      const result = await promoteApp(app.name, tag)
      if (result.kind === 'failed' && result.tag) {
        // Only shown: the user has to confirm the new tag.
        setAnswered(result.tag)
      }
      setState(result)
    } catch {
      setState({ kind: 'no answer' })
    }
  }

  const sending = state.kind === 'sending'
  return (
    <div className="card form">
      {(state.kind === 'failed' || state.kind === 'no answer') && (
        <Problem state={state} ref={outcome}
          again="You can send it again: an application never has two open promotions." />
      )}
      <p>
        Prod has the tag <code>{prod}</code>. It will get <code>{tag}</code>, the tag dev has in Git.
      </p>
      <Warning
        tag={tag}
        moved={tag !== first}
        status={apps.data?.find((candidate) => candidate.name === app.name)?.status?.dev}
      />
      <p>
        This opens a pull request; prod changes when a person merges it. The status of dev can be a
        few minutes behind Git, so check that dev works on this tag first.
      </p>
      <div className="actions">
        <button type="button" className="pill solid" disabled={sending} onClick={send}>
          {sending ? 'Opening the pull request…' : 'Open pull request'}
        </button>
        <button type="button" className="pill" disabled={sending} onClick={() => navigate(back)}>
          Cancel
        </button>
      </div>
    </div>
  )
}

/** Says when nothing shows that dev is well. It does not stop the promotion. */
function Warning({ tag, moved, status }: { tag: string; moved: boolean; status: EnvStatus | undefined }) {
  let reason
  if (moved) {
    reason = `dev changed to ${tag} after this page was loaded, so the status may be of an earlier tag.`
  } else if (!status) {
    reason = 'the live status of dev is unknown.'
  } else if (!isOk(status)) {
    reason = `dev is ${status.sync || 'Unknown'} · ${status.health || 'Unknown'}.`
  } else {
    return null
  }
  return (
    <p className="warning">
      <strong>Warning:</strong> {reason}
    </p>
  )
}

export function PromotePage({ name }: { name: string }) {
  const { apps, applications } = useData()
  useTitle(`Promote ${name} - Orbit`)
  if (!applications) {
    return apps.failed ? <h1>The applications cannot be read.</h1> : <Skeleton className="page" count={2} />
  }
  const app = applications.find((candidate) => candidate.name === name)
  if (!app) {
    return <UnknownApp name={name} apps={applications} />
  }
  if (!app.error && app.tags.prod === undefined) {
    return <MissingEnv app={app} env="prod" />
  }
  return (
    <div className="enter narrow">
      <h1 className="big">Promote {app.name}</h1>
      <ErrorBoundary what="The promotion">
        {app.error ? <p className="card">{app.error}</p> : <Promotion key={app.name} app={app} />}
      </ErrorBoundary>
    </div>
  )
}
