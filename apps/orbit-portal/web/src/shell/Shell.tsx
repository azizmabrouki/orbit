import { useEffect, useRef, type MouseEvent, type ReactNode } from 'react'
import { BottomBar, SideMenu } from './Menu.tsx'
import { usePath, type Route } from './router.tsx'

/** The frame of every page: the menu and the page's content. */
export function Shell({ route, children }: { route: Route; children: ReactNode }) {
  const path = usePath()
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
