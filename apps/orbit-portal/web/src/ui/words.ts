import type { EnvHealth, Reason, Status } from '../api/client.ts'
import type { Env } from '../api/model.ts'
import { formatMemory, formatShare } from './format.ts'

const names: Record<Status, string> = {
  healthy: 'Healthy',
  deploying: 'Deploying',
  warning: 'Warning',
  problem: 'Problem',
  unknown: 'Unknown',
}

/**
 * The word for a status. A healthy environment with numbers that could not be
 * read is only known to be in step with Git, so it is not called healthy.
 */
export function statusName(health: EnvHealth): string {
  return health.status === 'healthy' && health.unchecked?.length ? 'In step' : names[health.status]
}

function reasonSentence(reason: Reason): string {
  switch (reason.code) {
    case 'argo cd unreadable':
      return 'Argo CD cannot be read.'
    case 'no application':
      return 'The first version is starting.'
    case 'argo cd unknown':
      return 'Argo CD cannot tell its state.'
    case 'degraded':
      return 'Argo CD calls it degraded.'
    case 'missing':
      return 'Part of it is missing from the cluster.'
    case 'replicas':
      return `${reason.ready ?? 0} of ${reason.wanted ?? 0} replicas ${reason.ready === 1 ? 'is' : 'are'} ready.`
    case 'errors':
      return `${formatShare(reason.errorShare ?? 0)} of requests fail with a server error.`
    case 'out of sync':
      return 'The cluster does not match Git.'
    case 'suspended':
      return 'Argo CD calls it suspended.'
    case 'memory':
      return reason.memory
        ? `Memory is close to its limit: ${formatMemory(reason.memory.usedBytes, reason.memory.limitBytes)}.`
        : 'Memory is close to its limit.'
    case 'progressing':
      return 'A change is being rolled out.'
  }
}

/** Everything that is true about an environment, the most serious first. */
export function findings(env: Env): string[] {
  if (env.error) {
    return [env.error]
  }
  if (!env.health) {
    return ['Checking its status.']
  }
  if (env.health.reasons?.length) {
    return env.health.reasons.map(reasonSentence)
  }
  return env.health.unchecked?.includes('replicas')
    ? ['It matches Git.']
    : ['It matches Git and all replicas are ready.']
}

const numbers = ['No', 'One', 'Two', 'Three', 'Four', 'Five', 'Six', 'Seven', 'Eight', 'Nine', 'Ten']

export function inWords(count: number): string {
  return numbers[count] ?? String(count)
}
