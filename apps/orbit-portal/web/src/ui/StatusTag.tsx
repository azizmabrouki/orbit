import type { EnvHealth } from '../api/client.ts'
import { Icon } from './Icon.tsx'
import { statusName } from './words.ts'

/** A status as icon and word. Never by colour alone. */
export function StatusTag({ health }: { health?: EnvHealth }) {
  if (!health) {
    return <span className="state">Checking</span>
  }
  const tone = health.status === 'problem' ? ' bad' : health.status === 'warning' ? ' warn' : ''
  return (
    <span className={`state${tone}`}>
      <Icon name={health.status} />
      {statusName(health)}
    </span>
  )
}
