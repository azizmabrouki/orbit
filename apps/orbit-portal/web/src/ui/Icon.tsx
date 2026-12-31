import type { ReactNode } from 'react'

const paths = {
  home: (
    <>
      <rect x="3" y="3" width="6" height="6" rx="2" />
      <rect x="11" y="3" width="6" height="6" rx="2" />
      <rect x="3" y="11" width="6" height="6" rx="2" />
      <rect x="11" y="11" width="6" height="6" rx="2" />
    </>
  ),
  plus: <path d="M10 4v12M4 10h12" />,
  go: <path d="M6 14 14 6M7.5 6H14v6.5" />,
  healthy: (
    <>
      <circle cx="10" cy="10" r="7" />
      <path d="m7 10.2 2.1 2.1L13.2 8" />
    </>
  ),
  problem: (
    <>
      <circle className="f" cx="10" cy="10" r="7.4" />
      <path className="m" d="m7.6 7.6 4.8 4.8m0-4.8-4.8 4.8" />
    </>
  ),
  warning: (
    <>
      <path className="f" d="M10 3.2 17.4 16H2.6z" />
      <path className="m" d="M10 8.2v3.4M10 13.8v.01" />
    </>
  ),
  deploying: (
    <>
      <circle cx="10" cy="10" r="7" />
      <path d="M10 13.4V6.8M7.3 9.4 10 6.7l2.7 2.7" />
    </>
  ),
  unknown: (
    <>
      <circle cx="10" cy="10" r="7" strokeDasharray="2.6" />
      <path d="M8.2 8.3a1.9 1.9 0 1 1 2.7 1.8c-.6.3-.9.7-.9 1.3M10 13.5v.01" />
    </>
  ),
  error: (
    <>
      <circle cx="10" cy="10" r="7" />
      <path d="m7.6 7.6 4.8 4.8m0-4.8-4.8 4.8" />
    </>
  ),
  up: <path d="M10 16V4.5M5.5 9 10 4.5 14.5 9" />,
  left: <path d="M12 5 7 10l5 5" />,
  right: <path d="m8 5 5 5-5 5" />,
  down: <path d="m5 8 5 5 5-5" />,
  close: <path d="m5.5 5.5 9 9m0-9-9 9" />,
  check: <path d="m4.5 10.5 3.7 3.7L15.5 6.5" />,
  copy: (
    <>
      <rect x="7" y="7" width="9" height="9" rx="2.5" />
      <path d="M4 12.5V6.5A2.5 2.5 0 0 1 6.5 4h6" />
    </>
  ),
  refresh: <path d="M15.8 8A6.2 6.2 0 1 0 16.2 11.5M16.2 4.5V8.2h-3.7" />,
  pull: (
    <>
      <circle cx="6" cy="5" r="2" />
      <circle cx="6" cy="15" r="2" />
      <circle cx="14" cy="15" r="2" />
      <path d="M6 7v6M14 13V9a3 3 0 0 0-3-3H9.5" />
    </>
  ),
  more: <path d="M5 10v.01M10 10v.01M15 10v.01" />,
  sun: (
    <>
      <circle cx="10" cy="10" r="3.2" />
      <path d="M10 3v1.5M10 15.5V17M3 10h1.5M15.5 10H17M5 5l1.1 1.1M13.9 13.9 15 15M15 5l-1.1 1.1M6.1 13.9 5 15" />
    </>
  ),
  flow: <path d="M3 13.5c3 0 3-7 6-7s3 7 8 3.5" />,
  clock: (
    <>
      <circle cx="10" cy="10" r="7" />
      <path d="M10 6v4.2l2.8 1.6" />
    </>
  ),
  chip: (
    <>
      <rect x="5" y="5" width="10" height="10" rx="2.5" />
      <path d="M8 2.5V5m4-2.5V5M8 15v2.5m4-2.5v2.5M2.5 8H5m-2.5 4H5m10-4h2.5M15 12h2.5" />
    </>
  ),
  diamond: <path d="M8.6 3.6a2 2 0 0 1 2.8 0l5 5a2 2 0 0 1 0 2.8l-5 5a2 2 0 0 1-2.8 0l-5-5a2 2 0 0 1 0-2.8z" />,
  rings: (
    <>
      <circle cx="7.6" cy="10" r="4.8" />
      <circle cx="12.4" cy="10" r="4.8" />
    </>
  ),
  layers: (
    <>
      <path d="M10 3.2 17 7l-7 3.8L3 7z" />
      <path d="m3 10.4 7 3.8 7-3.8M3 13.6l7 3.8 7-3.8" />
    </>
  ),
  hexagon: <path d="M10 2.8l6.2 3.6v7.2L10 17.2l-6.2-3.6V6.4z" />,
} satisfies Record<string, ReactNode>

export type IconName = keyof typeof paths

/** A decoration: the words beside it, or the name of its button, say the same. */
export function Icon({ name }: { name: IconName }) {
  return (
    <svg className="i" viewBox="0 0 20 20" aria-hidden="true">
      {paths[name]}
    </svg>
  )
}

/** The mark of Orbit. */
export function Logo() {
  return (
    <svg className="logo" viewBox="0 0 24 24" width="24" height="24" aria-hidden="true">
      <circle cx="12" cy="12" r="8.5" fill="none" stroke="currentColor" strokeWidth="3" />
      <circle className="moon" cx="18.6" cy="5.6" r="4.4" strokeWidth="1.6" />
    </svg>
  )
}
