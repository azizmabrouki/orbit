import { useEffect, useRef, useState } from 'react'
import { isOk, promoteApp, type EnvStatus, type Failed, type Opened } from './api.ts'
import { Problem } from './Problem.tsx'

// One value, so it cannot be sending and showing an answer at once.
type State =
  /** again: closed by Cancel. */
  | { kind: 'closed'; again?: boolean }
  | { kind: 'confirming' }
  | { kind: 'sending' }
  | { kind: 'no answer' }
  | Opened
  | Failed

/**
 * Asks for the pull request that gives prod the tag dev has. It first shows
 * what will change, and sends nothing until that is confirmed.
 */
export function PromoteApp({ name, dev, prod, devStatus }: {
  name: string
  /** The tags of the two environments. */
  dev: string
  prod: string
  devStatus: EnvStatus | undefined
}) {
  const [state, setState] = useState<State>({ kind: 'closed' })
  // Dev's tag, or a newer one the server answered with.
  const [tag, setTag] = useState(dev)
  const panel = useRef<HTMLDivElement>(null)
  const outcome = useRef<HTMLDivElement>(null)

  // Move to what appeared: the question, or the answer.
  useEffect(() => {
    if (state.kind === 'confirming') {
      panel.current?.focus()
    } else {
      outcome.current?.focus()
    }
  }, [state])

  async function send() {
    setState({ kind: 'sending' })
    try {
      const result = await promoteApp(name, tag)
      if (result.kind === 'failed' && result.tag) {
        // Only shown: the user has to confirm the new tag.
        setTag(result.tag)
      }
      setState(result)
    } catch {
      setState({ kind: 'no answer' })
    }
  }

  // The page has these buttons once per application: their names say which.
  const label = (text: string) => ({ 'aria-label': `${text}: ${name}`, children: text })

  if (state.kind === 'closed') {
    return (
      <div>
        {/* After Cancel, the button that had the focus is gone. */}
        <button type="button" autoFocus={state.again} onClick={() => setState({ kind: 'confirming' })}
          {...label('Promote to prod')} />
      </div>
    )
  }

  if (state.kind === 'opened') {
    return (
      <div className="promotion outcome" ref={outcome} tabIndex={-1} role="status">
        <p>
          <a href={state.url}>Pull request #{state.number}</a> to promote {name} is open.
        </p>
        <p>
          Its checks run now. Once they pass and a person merges it, Argo CD deploys{' '}
          <code>{tag}</code> to prod within about 3 minutes.
        </p>
      </div>
    )
  }

  const sending = state.kind === 'sending'
  return (
    <div className="promotion" ref={panel} tabIndex={-1} role="group" aria-label={`Promote ${name} to prod`}>
      {(state.kind === 'failed' || state.kind === 'no answer') && (
        <Problem state={state} ref={outcome}
          again="You can send it again: an application never has two open promotions." />
      )}
      <p>
        Prod has the tag <code>{prod}</code>. It will get <code>{tag}</code>, the tag dev has in Git.
      </p>
      <Warning tag={tag} moved={tag !== dev} status={devStatus} />
      <p>
        This opens a pull request; prod changes when a person merges it. The status of dev can be a
        few minutes behind Git, so check that dev works on this tag first.
      </p>
      <div className="actions">
        <button type="button" disabled={sending} onClick={send}
          {...label(sending ? 'Opening the pull request…' : 'Open pull request')} />
        <button type="button" disabled={sending} onClick={() => setState({ kind: 'closed', again: true })}
          {...label('Cancel')} />
      </div>
    </div>
  )
}

/** Says when nothing shows that dev is well. It does not stop the promotion. */
function Warning({ tag, moved, status }: { tag: string; moved: boolean; status: EnvStatus | undefined }) {
  let reason
  if (moved) {
    reason = `dev changed to ${tag} after this page was loaded, so the status above may be of an earlier tag.`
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
