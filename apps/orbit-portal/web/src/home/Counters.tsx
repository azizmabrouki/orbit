import type { Status } from '../api/client.ts'
import type { Env } from '../api/model.ts'
import { Dots } from '../ui/Dots.tsx'
import { Icon } from '../ui/Icon.tsx'
import { Tip } from '../ui/Tip.tsx'

const counters: { status: Status; word: string }[] = [
  { status: 'healthy', word: 'Healthy' },
  { status: 'deploying', word: 'Deploying' },
  { status: 'warning', word: 'Warning' },
  { status: 'problem', word: 'Problem' },
  { status: 'unknown', word: 'Unknown' },
]

/** How many environments have each status. A counter points out its cards. */
export function Counters({
  envs,
  pinned,
  onPin,
  onPoint,
}: {
  envs: Env[]
  pinned?: Status
  onPin: (status?: Status) => void
  onPoint: (status?: Status) => void
}) {
  const inStep = envs.some((env) => env.health?.status === 'healthy' && env.health.unchecked?.length)
  return (
    <div className="counts" role="group" aria-label="Point out by status">
      {counters.map(({ status, word }) => {
        const count = envs.filter((env) => env.health?.status === status).length
        if (status === 'unknown' && count === 0) {
          return null
        }
        const pressed = pinned === status && count > 0
        return (
          <Tip
            key={status}
            content={count === 0 ? 'None right now' : pressed ? 'Show all again' : 'Point these out'}
          >
            {(describedBy) => (
              <button
                type="button"
                className={count === 0 ? 'count zero' : 'count'}
                aria-disabled={count === 0 || undefined}
                aria-pressed={pressed}
                aria-describedby={describedBy}
                onClick={() => {
                  if (count > 0) {
                    onPin(pressed ? undefined : status)
                    // The second click shows all again, with the pointer still here.
                    onPoint(pressed ? undefined : status)
                  }
                }}
                onMouseEnter={() => count > 0 && onPoint(status)}
                onMouseLeave={() => onPoint(undefined)}
                onFocus={() => count > 0 && onPoint(status)}
                onBlur={() => onPoint(undefined)}
              >
                <Dots text={String(count)} pitch={5.4} label={String(count)} />
                <span className="tag">
                  <Icon name={status} />
                  {status === 'healthy' && inStep ? 'In step' : word}
                </span>
              </button>
            )}
          </Tip>
        )
      })}
    </div>
  )
}
