import type { Health, Status } from '../api/client.ts'
import type { Application, Env } from '../api/model.ts'
import { inWords } from '../ui/words.ts'

/**
 * The status sentence in two lines. retry is "Trying again in 24 s." or
 * empty. The first rule that applies wins, the most serious first.
 */
export function headline(apps: Application[], health: Health | undefined, retry: string): [string, string] {
  if (health && health.sources.git !== 'ready') {
    return ['The status is unknown.', `Git does not answer. ${retry}`.trim()]
  }
  if (apps.length === 0) {
    return [
      'Nothing runs here yet.',
      'Fill in one form. Orbit opens a pull request with everything the application needs.',
    ]
  }
  if (!health) {
    return ['Looking at your applications.', 'This can take a few seconds.']
  }
  if (health.sources.argocd !== 'ready') {
    return health.sources.argocd === 'unavailable'
      ? [
          'The status is unknown.',
          `Argo CD does not answer. Everything else on this page is current. ${retry}`.trim(),
        ]
      : ['The status is unknown.', 'This portal has no access to Argo CD.']
  }

  const envs = apps.flatMap((app) => app.envs)
  const count = (status: Status) => envs.filter((env) => env.health?.status === status).length
  const broken = apps.filter((app) => app.error)
  const starting = apps.filter((app) => !app.error && app.envs.some(isStarting))
  const healthy = count('healthy')
  const others = healthy > 0 ? `The other ${healthy} ${healthy === 1 ? 'is' : 'are'} healthy.` : ''

  const needing = count('problem') + count('warning')
  if (needing > 0) {
    const deploying = count('deploying')
    return [
      `${inWords(needing)} ${needing === 1 ? 'needs' : 'need'} you.`,
      deploying > 0 ? `${deploying} ${deploying === 1 ? 'is' : 'are'} deploying.` : others,
    ]
  }
  if (broken.length > 0) {
    return [
      broken.length === 1 ? `${broken[0]!.name} cannot be read.` : `${inWords(broken.length)} cannot be read.`,
      `Its files in Git have an error. ${others}`.trim(),
    ]
  }
  if (starting.length > 0) {
    return [
      starting.length === 1 ? `${starting[0]!.name} is starting.` : `${inWords(starting.length)} are starting.`,
      `Its first version is on the way. ${others}`.trim(),
    ]
  }
  const unknown = count('unknown')
  if (unknown > 0) {
    return [`${inWords(unknown)} ${unknown === 1 ? 'is' : 'are'} unknown.`, `Argo CD cannot tell the state. ${others}`.trim()]
  }
  const deploying = count('deploying')
  if (deploying > 0) {
    return ['Nothing needs you.', `${deploying} ${deploying === 1 ? 'is' : 'are'} deploying.`]
  }
  if (envs.some((env) => env.health?.unchecked?.length)) {
    const what =
      health.sources.prometheus === 'ready'
        ? 'Some numbers could not be read.'
        : health.sources.prometheus === 'unavailable'
          ? `Traffic, errors and memory are unknown. ${retry}`.trim()
          : 'This portal has no access to Prometheus.'
    return ['Everything is in step with Git.', what]
  }
  return ['Everything is running.', `${envs.length} ${envs.length === 1 ? 'environment matches' : 'environments match'} Git.`]
}

export function isStarting(env: Env): boolean {
  return env.health?.reasons?.some((reason) => reason.code === 'no application') ?? false
}
