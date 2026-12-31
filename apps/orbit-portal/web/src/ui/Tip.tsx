import { useId, useState, type ReactNode } from 'react'

/**
 * A tooltip or hover card at its trigger: it opens on hover after a short
 * moment and on focus at once, and Escape closes it. The pointer can move into
 * it. The trigger is what children renders; it takes the id to be described by.
 */
export function Tip({
  content,
  card = false,
  above = false,
  children,
}: {
  content: ReactNode
  card?: boolean
  above?: boolean
  children: (describedBy: string) => ReactNode
}) {
  const id = useId()
  const [closed, setClosed] = useState(false)
  return (
    <span
      className="tip-at"
      data-closed={closed || undefined}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          setClosed(true)
        }
      }}
      onMouseLeave={() => setClosed(false)}
      onBlur={() => setClosed(false)}
    >
      {children(id)}
      <span id={id} role="tooltip" className={`${card ? 'hovercard' : 'tip'}${above ? ' above' : ''}`}>
        {content}
      </span>
    </span>
  )
}
