import type { EnvSignals } from '../api/client.ts'
import { short } from './format.ts'

/** The request rate as a card shows it. Never 0 where there is nothing to say. */
export function rate(signals?: EnvSignals): { value: string; unit: string; label: string } {
  if (signals?.traffic === 'measured' && signals.requestsPerSecond !== undefined) {
    const value = short(signals.requestsPerSecond)
    return { value, unit: 'req/s', label: `${value} requests per second` }
  }
  const unit =
    signals?.traffic === 'none' ? 'No traffic' : signals?.traffic === 'no route' ? 'No route' : 'req/s'
  return { value: '–', unit, label: unit === 'req/s' ? 'No data' : unit }
}
