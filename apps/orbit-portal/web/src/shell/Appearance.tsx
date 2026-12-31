import { useId } from 'react'
import { setPreferences, usePreferences, type Theme } from './preferences.ts'

const themes: { value: Theme; name: string }[] = [
  { value: 'system', name: 'System' },
  { value: 'light', name: 'Light' },
  { value: 'dark', name: 'Dark' },
]

export function Appearance() {
  const { theme, movement } = usePreferences()
  const name = useId()
  return (
    <>
      <fieldset className="seg wide">
        <legend className="vh">Theme</legend>
        {themes.map((option) => (
          <label key={option.value}>
            <input
              type="radio"
              name={name}
              checked={theme === option.value}
              onChange={() => setPreferences({ theme: option.value })}
            />
            <span>{option.name}</span>
          </label>
        ))}
      </fieldset>
      <button
        type="button"
        role="switch"
        aria-checked={movement}
        className="tog"
        onClick={() => setPreferences({ movement: !movement })}
      >
        Movement
        <i aria-hidden="true" />
      </button>
    </>
  )
}
