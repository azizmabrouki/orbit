import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import type { EnvHealth, Health } from '../api/client.ts'
import { allReady, healthy, openAt, server, shop, withHealth, type Server } from '../test/portal.tsx'

/** The page's status sentence, once the status is known. */
async function sentence(expected: string) {
  expect(await screen.findByRole('heading', { level: 1, name: expected })).toBeVisible()
}

const envs = (dev: EnvHealth, prod: EnvHealth = healthy) => withHealth(server(), 'shop', { dev, prod })

const sources = (changes: Partial<Health['sources']>): Server => {
  const state = server()
  state.health.sources = { ...allReady, ...changes }
  return state
}

const degraded: EnvHealth = { status: 'problem', reasons: [{ code: 'degraded' }] }

test.each<[string, Server, string]>([
  ['all is well', server(), 'Everything is running. 2 environments match Git.'],
  ['one has a problem', envs(degraded), 'One needs you. The other 1 is healthy.'],
  ['two need attention', envs(degraded, { status: 'warning' }), 'Two need you.'],
  [
    'one is rolled out',
    envs({ status: 'deploying', reasons: [{ code: 'progressing' }] }),
    'Nothing needs you. 1 is deploying.',
  ],
  [
    'one has no application yet',
    envs({ status: 'unknown', reasons: [{ code: 'no application' }] }),
    'shop is starting. Its first version is on the way. The other 1 is healthy.',
  ],
  [
    'Argo CD cannot tell',
    envs({ status: 'unknown', reasons: [{ code: 'argo cd unknown' }] }),
    'One is unknown. Argo CD cannot tell the state. The other 1 is healthy.',
  ],
  [
    'numbers are missing',
    envs({ status: 'healthy', unchecked: ['errors'] }),
    'Everything is in step with Git. Some numbers could not be read.',
  ],
])('says so when %s', async (_, state, expected) => {
  openAt('/', state)

  await sentence(expected)
  expect(screen.getByText(/^Checked /)).toBeVisible()
})

test.each<[string, Server, RegExp]>([
  ['Git', sources({ git: 'unavailable' }), /^The status is unknown\. Git does not answer\./],
  ['Argo CD', sources({ argocd: 'unavailable' }), /^The status is unknown\. Argo CD does not answer\./],
])('claims nothing when %s does not answer', async (_, state, expected) => {
  openAt('/', state)

  expect(await screen.findByRole('heading', { level: 1, name: expected })).toBeVisible()
})

test('never counts an application that cannot be read as healthy', async () => {
  const broken = { ...shop, error: 'apps/shop/env/dev.yaml: not YAML' }
  openAt('/', server({ apps: [broken] }))

  await sentence('shop cannot be read. Its files in Git have an error.')
  expect(screen.getByRole('button', { name: /Healthy/ })).toHaveAttribute('aria-disabled', 'true')
  const card = screen.getByRole('link', { name: 'shop dev' }).closest('article')!
  expect(card).toHaveTextContent('apps/shop/env/dev.yaml: not YAML')
  expect(card).not.toHaveTextContent('Healthy')
})

test('shows a card for each environment, with its finding and tag', async () => {
  openAt('/', envs(degraded))
  await sentence('One needs you. The other 1 is healthy.')

  const card = screen.getByRole('link', { name: 'shop dev' }).closest('article')!
  expect(card).toHaveTextContent('Argo CD calls it degraded.')
  expect(within(card).getByText('30aad4c')).toBeVisible()
  expect(within(card).getByRole('button', { name: 'Copy the tag 30aad4c' })).toBeVisible()
  expect(screen.getByRole('link', { name: 'shop dev' })).toHaveAttribute('href', '/apps/shop/dev/overview')
})

test('points out the cards of a counter, and shows all again', async () => {
  const user = userEvent.setup()
  openAt('/', envs(degraded))
  await sentence('One needs you. The other 1 is healthy.')
  const card = (name: string) => screen.getByRole('link', { name }).closest('li')!
  const problem = screen.getByRole('button', { name: /Problem/ })

  problem.focus()
  await user.keyboard('{Enter}')
  expect(problem).toHaveAttribute('aria-pressed', 'true')
  expect(card('shop prod')).toHaveClass('faded')
  expect(card('shop dev')).not.toHaveClass('faded')

  await user.keyboard('{Enter}')
  expect(problem).toHaveAttribute('aria-pressed', 'false')
  expect(card('shop prod')).not.toHaveClass('faded')
})

test('shows the Unknown counter only while something is unknown', async () => {
  openAt('/')
  await sentence('Everything is running. 2 environments match Git.')

  expect(screen.queryByRole('button', { name: /Unknown/ })).not.toBeInTheDocument()
})

test('leads to the first application when there is none', async () => {
  openAt('/', server({ apps: [] }))

  expect(await screen.findByRole('heading', { name: 'Your first application' })).toBeVisible()
  expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent('Nothing runs here yet.')
  expect(screen.getAllByRole('link', { name: 'Create application' })[0]).toHaveAttribute('href', '/create')
})

test('shows no environment other than dev and prod', async () => {
  openAt('/', server({ apps: [{ ...shop, tags: { ...shop.tags, staging: 'abcdef1' } }] }))

  expect(await screen.findByRole('link', { name: 'shop dev' })).toBeVisible()
  expect(screen.queryByRole('link', { name: 'shop staging' })).not.toBeInTheDocument()
})
