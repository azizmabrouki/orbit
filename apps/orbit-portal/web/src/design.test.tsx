// The rules of the design that are easy to break.
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test } from 'vitest'
import type { EnvHealth } from './api/client.ts'
import app from './styles/app.css?raw'
import home from './styles/home.css?raw'
import motion from './styles/motion.css?raw'
import tokens from './styles/tokens.css?raw'
import { openAt, server, shop, withHealth } from './test/portal.tsx'

afterEach(() => window.localStorage.clear())

/** The declarations of every rule whose selector matches. */
function rules(css: string, selector: RegExp): string {
  return [...css.replace(/\/\*[\s\S]*?\*\//g, '').matchAll(/([^{}]+)\{([^{}]*)\}/g)]
    .filter((rule) => selector.test(rule[1]!))
    .map((rule) => rule[2])
    .join('\n')
}

test('no red and no blue on a coloured card', () => {
  // Coloured cards are the environment cards and the status card: nothing
  // styled on or in them may use the two colours.
  for (const css of [home, app]) {
    const coloured = rules(css, /\.(env|skin|hero|say|num|ln|who|corner|sg|waves|state)\b/)
    expect(coloured).not.toBe('')
    // The focus ring is the one blue thing that may touch a card.
    expect(coloured.replace(/outline:[^;]*;/g, '')).not.toMatch(/var\(--(alert|alert-in|live|move)\b/)
  }
  // And no gradient is made of them.
  const gradients = rules(tokens, /\.a-/)
  expect(gradients).not.toBe('')
  expect(gradients).not.toMatch(/var\(--(alert|alert-in|live|move)\b/)
})

test('a faded card stays readable', () => {
  // A click on a counter keeps the fade, so only the card's layers may go
  // see-through, never the card or its text.
  const card = rules(home, /\.faded(?!.*\.(skin|waves))/)
  expect(card).toContain('--ink: var(--ink2)')
  expect(card).not.toMatch(/opacity/)
})

const cases: [string, EnvHealth, number][] = [
  ['healthy', { status: 'healthy' }, 0],
  ['deploying', { status: 'deploying', reasons: [{ code: 'progressing' }] }, 0],
  ['unknown', { status: 'unknown', reasons: [{ code: 'argo cd unknown' }] }, 0],
  ['warning', { status: 'warning', reasons: [{ code: 'out of sync' }] }, 1],
  ['problem', { status: 'problem', reasons: [{ code: 'degraded' }] }, 3],
]

test.each(cases)('a %s card has %i-style waves only if it needs attention', async (status, health, waves) => {
  openAt('/', withHealth(server(), 'shop', { dev: health, prod: { status: 'healthy' } }))
  const card = (await screen.findByRole('link', { name: 'shop dev' })).closest('article')!
  await within(card).findByText(new RegExp(status === 'healthy' ? 'Healthy' : status, 'i'), {
    selector: '.state, .state *',
  })

  expect(card.querySelectorAll('.waves i')).toHaveLength(waves)
})

test('everything stands still with reduced motion', () => {
  const reduced = motion.slice(motion.indexOf('@media (prefers-reduced-motion: reduce)'))
  expect(reduced).toMatch(/\*,\s*\*::before,\s*\*::after\s*\{\s*animation: none !important;\s*transition: none !important;/)
  expect(reduced).toMatch(/\.waves\s*\{\s*display: none;/)
})

test('everything stands still with Movement off, which the browser remembers', async () => {
  expect(motion).toMatch(
    /:root\[data-calm\] \*,[^{]*\{\s*animation: none !important;\s*transition: none !important;/,
  )
  expect(motion).toMatch(/:root\[data-calm\] \.waves\s*\{\s*display: none;/)

  const user = userEvent.setup()
  openAt('/', server({ apps: [shop] }))
  await user.click((await screen.findAllByRole('button', { name: /Appearance/ }))[0]!)
  const movement = screen.getByRole('switch', { name: 'Movement' })
  expect(movement).toBeChecked()

  await user.click(movement)

  expect(movement).not.toBeChecked()
  expect(document.documentElement).toHaveAttribute('data-calm')
  expect(window.localStorage.getItem('orbit.movement')).toBe('off')
})
