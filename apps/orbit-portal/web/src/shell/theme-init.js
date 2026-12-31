// Runs before the first paint, so that a chosen dark theme never flashes light.
// It is a file of its own because the content security policy allows no
// inline script.
try {
  const root = document.documentElement
  const stored = localStorage.getItem('orbit.theme')
  const dark = stored === 'dark' || (stored !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)
  root.dataset.theme = dark ? 'dark' : 'light'
  if (localStorage.getItem('orbit.movement') === 'off') {
    root.dataset.calm = ''
  }
} catch {
  // Storage can be forbidden. The page then follows the light theme.
}
