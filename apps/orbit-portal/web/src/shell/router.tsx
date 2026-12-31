import { useEffect, useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent } from 'react'
import { flushSync } from 'react-dom'
import { movementAllowed } from './preferences.ts'

export type Route =
  | { page: 'home' }
  | { page: 'create' }
  | { page: 'promote'; app: string }
  | { page: 'overview'; app: string; env: 'dev' | 'prod' }
  | { page: 'unknown' }

/** The page of an address. Addresses of pages that do not exist yet are unknown. */
export function parseRoute(path: string): Route {
  if (path === '/') {
    return { page: 'home' }
  }
  if (path === '/create') {
    return { page: 'create' }
  }
  const [, apps, app, third, tab, ...rest] = path.split('/')
  if (apps === 'apps' && app && rest.length === 0) {
    // promote and rollback stand where the environment stands.
    if (third === 'promote' && tab === undefined) {
      return { page: 'promote', app }
    }
    if ((third === 'dev' || third === 'prod') && tab === 'overview') {
      return { page: 'overview', app, env: third }
    }
  }
  return { page: 'unknown' }
}

export const overviewPath = (app: string, env: string) => `/apps/${app}/${env}/overview`
export const promotePath = (app: string) => `/apps/${app}/promote`

const changed = 'orbit:navigate'

function subscribe(listener: () => void) {
  window.addEventListener('popstate', listener)
  window.addEventListener(changed, listener)
  return () => {
    window.removeEventListener('popstate', listener)
    window.removeEventListener(changed, listener)
  }
}

export function usePath(): string {
  return useSyncExternalStore(subscribe, () => window.location.pathname)
}

export function navigate(to: string) {
  function go() {
    window.history.pushState(null, '', to)
    window.dispatchEvent(new Event(changed))
    document.documentElement.scrollTop = 0
  }
  if (document.startViewTransition && movementAllowed()) {
    document.startViewTransition(() => flushSync(go))
  } else {
    go()
  }
}

/** A link within the portal. The browser still handles new tabs and windows. */
export function Link({ to, onClick, ...props }: AnchorHTMLAttributes<HTMLAnchorElement> & { to: string }) {
  function click(event: MouseEvent<HTMLAnchorElement>) {
    onClick?.(event)
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
      return
    }
    event.preventDefault()
    navigate(to)
  }
  return <a {...props} href={to} onClick={click} />
}

export function useTitle(title: string) {
  useEffect(() => {
    document.title = title
  }, [title])
}
