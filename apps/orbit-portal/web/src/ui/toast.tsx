import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'

const Toast = createContext<(message: string) => void>(() => {})

/** Shows a short message at the top. It is never the only place for what it says. */
export const useToast = () => useContext(Toast)

export function ToastProvider({ children }: { children: ReactNode }) {
  const [message, setMessage] = useState<{ text: string; id: number }>()
  const show = useCallback((text: string) => setMessage((last) => ({ text, id: (last?.id ?? 0) + 1 })), [])

  useEffect(() => {
    if (!message) {
      return
    }
    const timer = window.setTimeout(() => setMessage(undefined), 6000)
    return () => window.clearTimeout(timer)
  }, [message])

  return (
    <Toast value={show}>
      {children}
      {/* Always there, so that a screen reader hears what appears in it. */}
      <div className={message ? 'toast on' : 'toast'} role="status">
        {message?.text}
      </div>
    </Toast>
  )
}
