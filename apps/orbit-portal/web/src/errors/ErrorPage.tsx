import type { ReactNode } from 'react'
import { Dots } from '../ui/Dots.tsx'

/** A page that has nothing but what went wrong and where to go from here. */
export function ErrorPage({ code, title, children }: { code?: string; title: string; children?: ReactNode }) {
  return (
    <div className="lost">
      {code && (
        <div className="huge">
          <Dots text={code} pitch={16} label={code} />
        </div>
      )}
      <h1>{title}</h1>
      {children}
    </div>
  )
}
