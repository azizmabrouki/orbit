import type { Ref } from 'react'
import type { Failed } from '../api/client.ts'
import { Icon } from '../ui/Icon.tsx'

/** Why no pull request was opened, or that nobody knows. */
export function Problem({
  state,
  again,
  ref,
}: {
  state: Failed | { kind: 'no answer' }
  /** What happens when the same request is sent again. */
  again: string
  ref: Ref<HTMLDivElement>
}) {
  return (
    <div className="outcome problem" ref={ref} tabIndex={-1} role="alert">
      <Icon name="error" />
      {state.kind === 'failed' ? (
        <p>
          Not completed: {state.error}. {state.url && <a href={state.url}>See the pull request</a>}
        </p>
      ) : (
        <p>The portal did not answer, so the pull request may or may not be open. {again}</p>
      )}
    </div>
  )
}
