import type { Env } from '../api/model.ts'
import { formatDuration, formatShare, mebibytes, short } from '../ui/format.ts'
import { Dots } from '../ui/Dots.tsx'
import { Icon, type IconName } from '../ui/Icon.tsx'

type Reading = { value: string; unit: string; note: string }

/** What a number that is not there is called. Never 0 where nothing was read. */
function missing(entry: Env): string {
  switch (entry.signals?.traffic) {
    case 'none':
      return 'No traffic'
    case 'no route':
      return 'No route'
    default:
      return 'Unknown'
  }
}

function readings(entry: Env): { name: string; icon: IconName; reading: Reading }[] {
  const { signals } = entry
  const measured = signals?.traffic === 'measured'
  const none = (note: string): Reading => ({ value: '–', unit: '', note })
  const rate = signals?.requestsPerSecond
  const errors = signals?.errorShare
  const p95 = signals?.p95Seconds
  const memory = signals?.memory
  const duration = p95 === undefined ? undefined : formatDuration(p95).split(' ')
  return [
    {
      name: 'Requests',
      icon: 'flow',
      reading:
        measured && rate !== undefined
          ? { value: short(rate), unit: 'req/s', note: 'Over the last 2 minutes' }
          : none(missing(entry)),
    },
    {
      name: 'Server errors (5xx)',
      icon: 'error',
      reading:
        measured && errors !== undefined
          ? { value: formatShare(errors).replace(' %', ''), unit: '%', note: 'Of all requests' }
          : none(missing(entry)),
    },
    {
      name: 'Response time',
      icon: 'clock',
      reading:
        measured && duration
          ? { value: duration[0]!, unit: duration[1]!, note: '95 of 100 requests are faster' }
          : none(missing(entry)),
    },
    {
      name: memory && memory.container !== 'app' ? `Memory (${memory.container})` : 'Memory',
      icon: 'chip',
      reading: memory
        ? { value: mebibytes(memory.usedBytes), unit: `of ${mebibytes(memory.limitBytes)} MiB`, note: 'Used of its limit' }
        : none('Unknown'),
    },
  ]
}

/** The four numbers of today. */
export function Numbers({ entry }: { entry: Env }) {
  return (
    <ul className="ws">
      {readings(entry).map(({ name, icon, reading }) => (
        <li key={name} className="card w">
          <h2 className="t">
            <Icon name={icon} />
            {name}
          </h2>
          <p className="n">
            <Dots text={reading.value} pitch={6} label={reading.value === '–' ? 'No data' : reading.value} />
            <span>{reading.unit}</span>
          </p>
          <p className="c">{reading.note}</p>
        </li>
      ))}
    </ul>
  )
}
