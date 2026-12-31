import { useSyncExternalStore } from 'react'

export type Theme = 'system' | 'light' | 'dark'

// The same keys as in theme-init.js, which applies them before the first paint.
const themeKey = 'orbit.theme'
const movementKey = 'orbit.movement'

function read(key: string): string | null {
  try {
    return window.localStorage.getItem(key)
  } catch {
    return null
  }
}

function write(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value)
  } catch {
    // The choice then holds until the page is reloaded.
  }
}

export type Preferences = { theme: Theme; movement: boolean }

function stored(): Preferences {
  const theme = read(themeKey)
  return {
    theme: theme === 'light' || theme === 'dark' ? theme : 'system',
    movement: read(movementKey) !== 'off',
  }
}

let current: Preferences | undefined
const listeners = new Set<() => void>()

function get(): Preferences {
  return (current ??= stored())
}

function apply() {
  const { theme, movement } = get()
  const system = window.matchMedia?.('(prefers-color-scheme: dark)').matches
  const root = document.documentElement
  root.dataset.theme = theme === 'system' ? (system ? 'dark' : 'light') : theme
  if (movement) {
    delete root.dataset.calm
  } else {
    root.dataset.calm = ''
  }
}

export function setPreferences(changes: Partial<Preferences>) {
  current = { ...get(), ...changes }
  write(themeKey, current.theme)
  write(movementKey, current.movement ? 'on' : 'off')
  apply()
  listeners.forEach((listener) => listener())
}

/** Applies the choices and follows the system while the theme is System. */
export function watchPreferences(): () => void {
  current = stored()
  apply()
  const query = window.matchMedia?.('(prefers-color-scheme: dark)')
  query?.addEventListener('change', apply)
  return () => query?.removeEventListener('change', apply)
}

export function movementAllowed(): boolean {
  return get().movement && !window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
}

export function usePreferences(): Preferences {
  return useSyncExternalStore((listener) => {
    listeners.add(listener)
    return () => listeners.delete(listener)
  }, get)
}
