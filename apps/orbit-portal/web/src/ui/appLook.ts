import type { IconName } from './Icon.tsx'

/**
 * How an application looks: its gradient and its icon. This is the only place
 * that knows applications by name. Any other one is neutral grey.
 */
const looks: Record<string, { gradient: string; icon: IconName }> = {
  'hello-orbit': { gradient: 'a-hello-orbit', icon: 'diamond' },
  'orbit-demo': { gradient: 'a-orbit-demo', icon: 'rings' },
  'orbit-portal': { gradient: 'a-orbit-portal', icon: 'layers' },
}

export function lookOf(app: string): { gradient: string; icon: IconName } {
  return looks[app] ?? { gradient: 'a-grey', icon: 'hexagon' }
}
