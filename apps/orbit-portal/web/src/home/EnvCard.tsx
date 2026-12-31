import type { CSSProperties } from 'react'
import type { Status } from '../api/client.ts'
import type { Env } from '../api/model.ts'
import { Link, overviewPath } from '../shell/router.tsx'
import { lookOf } from '../ui/appLook.ts'
import { CopyButton } from '../ui/CopyButton.tsx'
import { Dots } from '../ui/Dots.tsx'
import { Icon } from '../ui/Icon.tsx'
import { Ring } from '../ui/Ring.tsx'
import { rate } from '../ui/signalText.ts'
import { StatusTag } from '../ui/StatusTag.tsx'
import { findings } from '../ui/words.ts'

/** The waves of a card that needs attention: three for a problem, one slow one for a warning. */
export function Waves({ status }: { status?: Status }) {
  if (status !== 'problem' && status !== 'warning') {
    return null
  }
  return (
    <span className={status === 'warning' ? 'waves slow' : 'waves'} aria-hidden="true">
      <i />
      {status === 'problem' && (
        <>
          <i />
          <i />
        </>
      )}
    </span>
  )
}

/** One application in one environment. The whole card opens its overview. */
export function EnvCard({ entry, faded, index }: { entry: Env; faded: boolean; index: number }) {
  const { app, env, health, signals, tag } = entry
  const look = lookOf(app)
  const status = health?.status
  const traffic = rate(signals)
  const share =
    signals?.ready !== undefined && signals.wanted ? signals.ready / signals.wanted : undefined
  const attention = status === 'problem' || status === 'warning'
  return (
    <li className={faded ? 'faded' : undefined} style={{ '--n': index } as CSSProperties}>
      <article className={`env notch ${look.gradient}`} data-status={status}>
        <span className="skin" aria-hidden="true" />
        <Waves status={status} />
        <div className="who">
          <Ring share={share}>
            <Icon name={look.icon} />
          </Ring>
          <span>
            <h2>
              {env ? (
                <Link
                  to={overviewPath(app, env)}
                  className="stretch"
                  onClick={(event) => {
                    // The chosen card grows into the page.
                    const card = event.currentTarget.closest<HTMLElement>('.env')
                    if (card) {
                      card.style.viewTransitionName = 'hero'
                    }
                  }}
                >
                  {app} <span className="vh">{env}</span>
                </Link>
              ) : (
                app
              )}
            </h2>
            <span aria-hidden="true">{env}</span>
          </span>
        </div>
        {env && (
          <span className="round corner" aria-hidden="true">
            {attention && (
              <span className="sg">
                <Icon name={status} />
              </span>
            )}
            <Icon name="go" />
          </span>
        )}
        <StatusTag health={health} />
        <p className="say">{findings(entry)[0]}</p>
        <div className="num">
          <Dots text={traffic.value} pitch={4.4} label={traffic.label} />
          <span aria-hidden="true">{traffic.unit}</span>
        </div>
        {tag && (
          <div className="ln">
            <code>{tag.slice(0, 7)}</code>
            <CopyButton tag={tag} />
          </div>
        )}
      </article>
    </li>
  )
}
