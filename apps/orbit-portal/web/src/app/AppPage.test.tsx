import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { healthy, openAt, server, shop, withHealth } from '../test/portal.tsx'

const page = '/apps/shop/dev/overview'

test('shows the status, the numbers of now and where to go deeper', async () => {
  const state = server()
  state.signals = {
    status: 'ready',
    time: '2026-12-31T12:00:00Z',
    grafana: 'http://grafana.example.test',
    apps: {
      shop: {
        dev: {
          ready: 1,
          wanted: 1,
          traffic: 'measured',
          requestsPerSecond: 2.5,
          errorShare: 0,
          p95Seconds: 0.012,
          memory: { container: 'app', usedBytes: 50 * 1024 * 1024, limitBytes: 128 * 1024 * 1024 },
        },
      },
    },
  }
  openAt(page, state)

  const status = await screen.findByRole('region', { name: 'Status' })
  expect(await within(status).findByRole('heading', { level: 2 })).toHaveTextContent('It matches Git')
  expect(within(status).getByText('Healthy')).toBeVisible()
  expect(status.querySelector('.waves')).toBeNull()
  const main = screen.getByRole('main')
  for (const [name, value, unit] of [
    ['Requests', '2.5', 'req/s'],
    ['Server errors (5xx)', '0', '%'],
    ['Response time', '12', 'ms'],
    ['Memory', '50', 'of 128 MiB'],
  ] as const) {
    const card = (await within(main).findByRole('heading', { name })).closest('li')!
    expect(await within(card).findByRole('img', { name: value })).toBeVisible()
    expect(card).toHaveTextContent(unit)
  }
  const grafana = await screen.findByRole('link', { name: 'Open in Grafana' })
  expect(grafana).toHaveAttribute('href', expect.stringMatching(/^http:\/\/grafana\.example\.test\/d\/.+shop/))
  expect(grafana).toHaveAttribute('target', '_blank')
  expect(grafana).toHaveAttribute('rel', 'noopener noreferrer')
})

test.each([
  ['no traffic', 'none', 'No traffic'],
  ['no route', 'no route', 'No route'],
  ['nothing to read', 'unknown', 'Unknown'],
] as const)('invents no numbers when there is %s', async (_, traffic, words) => {
  const state = server()
  state.signals = { status: 'ready', time: '2026-12-31T12:00:00Z', apps: { shop: { dev: { traffic } } } }
  openAt(page, state)

  const card = (await screen.findByRole('heading', { name: 'Requests' })).closest('li')!
  expect(await within(card).findByText(words)).toBeVisible()
  expect(within(screen.getByRole('main')).getAllByRole('img', { name: 'No data' })).toHaveLength(4)
})

test('shows only what works', async () => {
  openAt(page)
  await screen.findByRole('region', { name: 'Status' })

  const views = screen.getByRole('navigation', { name: 'Views' })
  expect(within(views).getAllByRole('link').map((link) => link.textContent)).toEqual(['Overview'])
  expect(screen.queryByRole('button', { name: /Roll back|Search/ })).not.toBeInTheDocument()
})

test('changes the environment', async () => {
  const user = userEvent.setup()
  openAt(page)
  const environments = await screen.findByRole('navigation', { name: 'Environment' })

  await user.click(within(environments).getByRole('link', { name: /prod/ }))

  expect(window.location.pathname).toBe('/apps/shop/prod/overview')
  expect(document.title).toBe('shop prod, Overview - Orbit')
})

test('shows waves on the status card of a problem', async () => {
  openAt(page, withHealth(server(), 'shop', { dev: { status: 'problem', reasons: [{ code: 'degraded' }] }, prod: healthy }))
  const status = await screen.findByRole('region', { name: 'Status' })

  expect(await within(status).findByRole('heading', { level: 2 })).toHaveTextContent('Argo CD calls it degraded.')
  expect(status.querySelectorAll('.waves i')).toHaveLength(3)
})

test('suggests the application that was probably meant', async () => {
  openAt('/apps/shp/dev/overview')

  expect(await screen.findByRole('heading', { name: 'No application is called shp.' })).toBeVisible()
  expect(screen.getByText(/Did you mean/)).toHaveTextContent('Did you mean shop?')
  expect(within(screen.getByRole('main')).getByRole('link', { name: 'shop' })).toHaveAttribute(
    'href',
    '/apps/shop/prod/overview',
  )
})

test('says so when no application is like the one asked for', async () => {
  openAt('/apps/warehouse/dev/overview')

  expect(await screen.findByText('It may have been removed from Git.')).toBeVisible()
})

test('says that the environment does not exist, and opens the one that does', async () => {
  const only = { name: 'shop', team: 'web', tags: { dev: '30aad4c' } }
  openAt('/apps/shop/prod/overview', server({ apps: [only] }))

  expect(await screen.findByRole('heading', { name: 'shop has no prod environment.' })).toBeVisible()
  expect(screen.getByRole('link', { name: 'Open dev' })).toHaveAttribute('href', page)
})

test('shows the error of an application that cannot be read', async () => {
  openAt(page, server({ apps: [{ ...shop, error: 'apps/shop/env/dev.yaml: not YAML' }] }))
  const status = await screen.findByRole('region', { name: 'Status' })

  expect(status).toHaveTextContent('apps/shop/env/dev.yaml: not YAML')
  expect(status).not.toHaveTextContent('Healthy')
})
