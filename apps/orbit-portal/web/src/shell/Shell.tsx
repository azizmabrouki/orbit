import { useEffect, useRef, type MouseEvent, type ReactNode } from 'react'
import { BottomBar, SideMenu } from './Menu.tsx'
import type { Route } from './router.tsx'

/**
 * The frame of every page: the menu and the page's content. The path comes from
 * the same place as the page: with its own subscription the shell would render
 * alone on back and forward, and focus the old page's heading.
 */
export function Shell({ path, route, children }: { path: string; route: Route; children: ReactNode }) {
  const main = useRef<HTMLElement>(null)
  const shown = useRef(path)

  // After a change of page, the focus goes to the new page's heading.
  useEffect(() => {
    if (shown.current === path) {
      return
    }
    shown.current = path
    const heading = main.current?.querySelector('h1')
    heading?.setAttribute('tabindex', '-1')
    heading?.focus({ preventScroll: true })
  }, [path])

  function skip(event: MouseEvent) {
    event.preventDefault()
    main.current?.focus()
  }

  return (
    <>
      <a href="#content" className="skip" onClick={skip}>
        Skip to content
      </a>
      <div className="app">
        <SideMenu route={route} />
        <main id="content" ref={main} tabIndex={-1}>
          {children}
        </main>
        <BottomBar route={route} />
      </div>
    </>
  )
}
