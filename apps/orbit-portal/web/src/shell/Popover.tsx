import { useEffect, useId, useRef, useState, type ReactNode } from 'react'

/**
 * A button with a pop-up at it, on a phone a sheet from the bottom. Escape or
 * a click outside closes it.
 */
export function Popover({
  title,
  className,
  button,
  children,
}: {
  title: string
  className: string
  button: ReactNode
  children: ReactNode
}) {
  const [open, setOpen] = useState(false)
  const id = useId()
  const root = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) {
      return
    }
    panel.current?.focus()
    function outside(event: Event) {
      if (!root.current?.contains(event.target as Node)) {
        setOpen(false)
      }
    }
    function escape(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        setOpen(false)
        trigger.current?.focus()
      }
    }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('focusin', outside)
    document.addEventListener('keydown', escape)
    return () => {
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('focusin', outside)
      document.removeEventListener('keydown', escape)
    }
  }, [open])

  return (
    <div className="pop-at" ref={root}>
      <button
        ref={trigger}
        type="button"
        className={className}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        {button}
      </button>
      {open && (
        <div className="pop" role="dialog" aria-labelledby={id} ref={panel} tabIndex={-1}>
          <h2 id={id}>{title}</h2>
          {children}
        </div>
      )}
    </div>
  )
}
