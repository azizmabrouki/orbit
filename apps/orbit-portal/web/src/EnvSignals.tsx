import type { ReactNode } from 'react'
import type { EnvSignals as Signals } from './api.ts'

const noData = 'No data'

/** The numbers of one application in one environment. */
export function EnvSignals({ signals }: { signals: Signals }) {
  const { ready, wanted, traffic, requestsPerSecond, errorShare, p95Seconds, memory } = signals
  return (
    <dl className="signals">
      <Signal name="Ready" attention={ready !== undefined && wanted !== undefined && ready < wanted}>
        {ready === undefined || wanted === undefined ? noData : `${ready} of ${wanted}`}
      </Signal>
      {traffic === 'measured' ? (
        <>
          <Signal name="Requests">{number(requestsPerSecond, formatRate)}</Signal>
          <Signal name="5xx" attention={errorShare !== undefined && errorShare > 0}>
            {number(errorShare, formatShare)}
          </Signal>
          <Signal name="p95 latency">{number(p95Seconds, formatDuration)}</Signal>
        </>
      ) : (
        <Signal name="Requests">
          {traffic === 'none' ? 'No traffic' : traffic === 'no route' ? 'No route' : noData}
        </Signal>
      )}
      <Signal
        name={memory && memory.container !== 'app' ? `Memory (${memory.container})` : 'Memory'}
        attention={memory !== undefined && memory.usedBytes >= 0.9 * memory.limitBytes}
      >
        {memory ? formatMemory(memory.usedBytes, memory.limitBytes) : noData}
      </Signal>
    </dl>
  )
}

/** One number with its name. attention makes it stand out, not by colour alone. */
function Signal({ name, attention = false, children }: { name: string; attention?: boolean; children: ReactNode }) {
  return (
    <div>
      <dt>{name}</dt>
      <dd className={attention ? 'attention' : undefined}>{children}</dd>
    </div>
  )
}

function number(value: number | undefined, format: (value: number) => string): string {
  return value === undefined ? noData : format(value)
}

/** Two digits are enough to read at a glance: 0.017, 4.6, 120. */
function short(value: number): string {
  return value.toLocaleString('en', value < 10 ? { maximumSignificantDigits: 2 } : { maximumFractionDigits: 0 })
}

function formatRate(perSecond: number): string {
  return `${short(perSecond)} req/s`
}

function formatShare(share: number): string {
  // Never 0 % when there were errors, and never 100 % when some answers were good.
  if (share > 0 && share < 0.001) {
    return '< 0.1 %'
  }
  const percent = share < 1 ? Math.min(share * 100, 99.9) : 100
  return `${percent.toLocaleString('en', { maximumFractionDigits: 1 })} %`
}

function formatDuration(seconds: number): string {
  return seconds < 1 ? `${short(seconds * 1000)} ms` : `${short(seconds)} s`
}

function formatMemory(used: number, limit: number): string {
  const mebibytes = (bytes: number) => Math.round(bytes / 1024 ** 2).toLocaleString('en')
  return `${mebibytes(used)} of ${mebibytes(limit)} MiB`
}
