import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { AppCatalog } from './AppCatalog.tsx'

// Only the network is faked: api.ts and AppCard run for real.
const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

const oneApp = {
  apps: [{ name: 'shop', team: 'web', tags: { dev: '2d758b8', prod: '4fac383' } }],
}

test('says it is loading until the server answers', () => {
  fetchMock.mockReturnValue(new Promise(() => {})) // never answers
  render(<AppCatalog />)

  expect(screen.getByRole('status')).toHaveTextContent('Loading applications')
})

test('lists the applications', async () => {
  fetchMock.mockResolvedValue(Response.json(oneApp))
  render(<AppCatalog />)

  expect(await screen.findByRole('heading', { name: 'shop' })).toBeVisible()
  expect(screen.getAllByRole('listitem')).toHaveLength(1)
  expect(screen.queryByText(/Loading applications/)).not.toBeInTheDocument()
})

test('says when there are no applications', async () => {
  fetchMock.mockResolvedValue(Response.json({ apps: [] }))
  render(<AppCatalog />)

  expect(await screen.findByText(/No applications/)).toBeVisible()
})

test('shows an error, and loads again on Retry using the keyboard', async () => {
  const user = userEvent.setup()
  fetchMock.mockResolvedValueOnce(Response.json({}, { status: 500 }))
  fetchMock.mockResolvedValueOnce(Response.json(oneApp))
  render(<AppCatalog />)

  expect(await screen.findByRole('alert')).toHaveTextContent('Cannot load the applications')

  await user.tab()
  expect(screen.getByRole('button', { name: 'Retry' })).toHaveFocus()
  await user.keyboard('{Enter}')

  expect(await screen.findByRole('heading', { name: 'shop' })).toBeVisible()
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
})

test('shows an error when the server cannot be reached', async () => {
  fetchMock.mockRejectedValue(new TypeError('Failed to fetch'))
  render(<AppCatalog />)

  expect(await screen.findByRole('alert')).toHaveTextContent('Cannot load the applications')
})
