import { render, screen } from '@testing-library/react'
import { beforeEach, expect, test, vi } from 'vitest'
import { Page } from './Page.tsx'

// Only the network is faked: every component runs for real.
const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

const apps = [
  { name: 'shop', team: 'web', tags: { dev: '2d758b8', prod: '4fac383' } },
  { name: 'blog', team: 'web', tags: { dev: '30aad4c', prod: '4fac383' } },
  { name: 'same', team: 'web', tags: { dev: '30aad4c', prod: '30aad4c' } },
  { name: 'new', team: 'web', tags: { dev: '30aad4c' } },
]

/** Renders the page of a server with these applications and this self-service answer. */
function renderPage(selfService: () => Promise<Response>) {
  fetchMock.mockImplementation((url) => {
    if (url === '/api/self-service') {
      return selfService()
    }
    return Promise.resolve(Response.json(url === '/api/apps' ? { apps } : { status: 'not configured' }))
  })
  render(<Page />)
}

test('offers to create, and to promote where the tags differ, asking for the state once', async () => {
  renderPage(() => Promise.resolve(Response.json({ status: 'ready' })))

  expect(await screen.findByRole('button', { name: 'Promote to prod: shop' })).toBeVisible()
  expect(screen.getByRole('button', { name: 'Create application' })).toBeVisible()
  const offers = screen.getAllByRole('button', { name: /^Promote to prod/ })
  expect(offers.map((button) => button.getAttribute('aria-label'))).toEqual([
    'Promote to prod: shop',
    'Promote to prod: blog',
  ])
  expect(fetchMock.mock.calls.filter(([url]) => url === '/api/self-service')).toHaveLength(1)
})

test.each([
  ['is not configured', () => Promise.resolve(Response.json({ status: 'not configured' })), /has no access to GitHub configured/],
  ['is unavailable', () => Promise.resolve(Response.json({ status: 'unavailable' })), /cannot get access to GitHub/],
  ['cannot be read', () => Promise.resolve(Response.json({}, { status: 500 })), /cannot get access to GitHub/],
  ['cannot be reached', () => Promise.reject(new TypeError('Failed to fetch')), /cannot get access to GitHub/],
])('shows the applications and offers nothing when self-service %s', async (_, selfService, reason) => {
  renderPage(selfService)

  expect(await screen.findByText(reason)).toBeVisible()
  expect(await screen.findByRole('heading', { name: 'shop' })).toBeVisible()
  expect(screen.queryByRole('button')).not.toBeInTheDocument()
})
