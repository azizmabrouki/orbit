import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import type { App, EnvStatus } from './api.ts'
import { AppCard } from './AppCard.tsx'

// Only the network is faked: api.ts and the card run for real.
const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

const pullRequest = 'https://github.com/octo/orbit/pull/7'
const healthy = { sync: 'Synced', health: 'Healthy' }
const shop: App = { name: 'shop', team: 'web', tags: { dev: '30aad4c', prod: '4fac383' } }

function offer() {
  return screen.queryByRole('button', { name: 'Promote to prod: shop' })
}

function panel() {
  return screen.getByRole('group', { name: 'Promote shop to prod' })
}

function sendButton() {
  return screen.getByRole('button', { name: 'Open pull request: shop' })
}

/** Renders the card and opens the question, with dev in the given state. */
async function openPanel(dev: EnvStatus | undefined = healthy) {
  const user = userEvent.setup()
  render(<AppCard canPromote app={{ ...shop, status: dev && { dev } }} />)
  await user.click(offer()!)
  return user
}

/** The tags sent, one per request. */
function sentTags() {
  return fetchMock.mock.calls.map(([url, init]) => {
    expect(url).toBe('/api/apps/shop/promote')
    expect(init).toMatchObject({ method: 'POST', headers: { 'Content-Type': 'application/json' } })
    const { tag, ...others } = JSON.parse(String(init!.body))
    expect(others).toEqual({})
    return tag
  })
}

test.each([
  ['the portal cannot promote', { ...shop }, false],
  ['the tags are the same', { ...shop, tags: { dev: '30aad4c', prod: '30aad4c' } }, true],
  ['there is no prod', { ...shop, tags: { dev: '30aad4c' } }, true],
  ['there is no dev', { ...shop, tags: { prod: '30aad4c' } }, true],
  ['the application cannot be read', { ...shop, error: 'shop/env/prod.yaml: bad YAML' }, true],
])('offers nothing when %s', (_, app, canPromote) => {
  render(<AppCard app={app as App} canPromote={canPromote} />)

  expect(offer()).not.toBeInTheDocument()
})

test('shows both tags and sends nothing before it is confirmed', async () => {
  const user = await openPanel()

  expect(panel()).toHaveFocus()
  expect(panel()).toHaveTextContent('Prod has the tag 4fac383. It will get 30aad4c')
  expect(panel()).toHaveTextContent(/can be a few minutes behind Git/)
  expect(panel()).not.toHaveTextContent(/Warning/)

  await user.click(screen.getByRole('button', { name: 'Cancel: shop' }))
  expect(offer()).toHaveFocus()
  expect(fetchMock).not.toHaveBeenCalled()
})

test.each<[string, EnvStatus | undefined, string]>([
  ['is not Synced', { sync: 'OutOfSync', health: 'Healthy' }, 'dev is OutOfSync · Healthy'],
  ['is not Healthy', { sync: 'Synced', health: 'Degraded' }, 'dev is Synced · Degraded'],
  ['has no health yet', { sync: 'Synced', health: '' }, 'dev is Synced · Unknown'],
  ['has an unknown status', undefined, 'the live status of dev is unknown'],
])('warns when dev %s, and still lets it be sent', async (_, status, reason) => {
  // The parameter's default would replace undefined.
  const user = userEvent.setup()
  render(<AppCard canPromote app={{ ...shop, status: status && { dev: status } }} />)
  await user.click(offer()!)

  expect(within(panel()).getByText('Warning:')).toBeVisible()
  expect(panel()).toHaveTextContent(`Warning: ${reason}`)
  expect(sendButton()).toBeEnabled()
})

test('sends the tag shown and links the pull request', async () => {
  const user = await openPanel()
  fetchMock.mockResolvedValueOnce(Response.json({ number: 7, url: pullRequest }, { status: 201 }))
  await user.click(sendButton())

  expect(await screen.findByRole('link', { name: 'Pull request #7' })).toHaveAttribute('href', pullRequest)
  expect(screen.getByRole('status')).toHaveTextContent(/promote shop is open.*person merges it.*30aad4c to prod/)
  expect(screen.getByRole('status')).toHaveFocus()
  expect(sentTags()).toEqual(['30aad4c'])
  expect(screen.queryByRole('button')).not.toBeInTheDocument()
})

test('sends one request while it waits', async () => {
  const user = await openPanel()
  let answer: (response: Response) => void = () => {}
  fetchMock.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)))
  await user.click(sendButton())

  const waiting = screen.getByRole('button', { name: 'Opening the pull request…: shop' })
  expect(waiting).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Cancel: shop' })).toBeDisabled()
  await user.click(waiting)
  expect(fetchMock).toHaveBeenCalledTimes(1)

  answer(Response.json({ number: 7, url: pullRequest }, { status: 201 }))
  expect(await screen.findByRole('link', { name: 'Pull request #7' })).toBeVisible()
})

test('links the promotion that is already open', async () => {
  const user = await openPanel()
  const error = 'a pull request for this application is already open'
  fetchMock.mockResolvedValueOnce(Response.json({ error, url: pullRequest }, { status: 409 }))
  await user.click(sendButton())

  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent(error)
  expect(alert).toHaveFocus()
  expect(screen.getByRole('link', { name: 'See the pull request' })).toHaveAttribute('href', pullRequest)
})

test('shows a newer dev tag, and sends it only when it is confirmed', async () => {
  const user = await openPanel()
  const error = 'dev now has the tag abcdef1, no longer 30aad4c'
  fetchMock.mockResolvedValueOnce(Response.json({ error, tag: 'abcdef1' }, { status: 409 }))
  await user.click(sendButton())

  expect(await screen.findByRole('alert')).toHaveTextContent(error)
  expect(screen.queryByRole('link')).not.toBeInTheDocument()
  expect(panel()).toHaveTextContent('Prod has the tag 4fac383. It will get abcdef1')
  // The Synced and Healthy on the card is not about that tag.
  expect(panel()).toHaveTextContent(/Warning: dev changed to abcdef1 after this page was loaded/)
  expect(sentTags()).toEqual(['30aad4c'])

  fetchMock.mockResolvedValueOnce(Response.json({ number: 7, url: pullRequest }, { status: 201 }))
  await user.click(sendButton())
  expect(await screen.findByRole('status')).toHaveTextContent('abcdef1 to prod')
  expect(sentTags()).toEqual(['30aad4c', 'abcdef1'])
})

test('says that self-service stopped working', async () => {
  const user = await openPanel()
  const error = 'self-service is unavailable: GitHub gave the portal no access'
  fetchMock.mockResolvedValueOnce(Response.json({ error, status: 'unavailable' }, { status: 503 }))
  await user.click(sendButton())

  expect(await screen.findByRole('alert')).toHaveTextContent(error)
  expect(sendButton()).toBeEnabled()
})

test('says which value the server refuses', async () => {
  const user = await openPanel()
  const answer = { error: 'some fields are not valid', fields: { tag: 'must be a Git commit SHA' } }
  fetchMock.mockResolvedValueOnce(Response.json(answer, { status: 400 }))
  await user.click(sendButton())

  expect(await screen.findByRole('alert')).toHaveTextContent('the tag must be a Git commit SHA')
})

test.each([
  ['the connection fails', () => Promise.reject(new TypeError('Failed to fetch'))],
  ['a proxy answers', () => Promise.resolve(new Response('Bad Gateway', { status: 502 }))],
])('does not claim that nothing happened when %s', async (_, answer) => {
  const user = await openPanel()
  fetchMock.mockImplementationOnce(answer)
  await user.click(sendButton())

  expect(await screen.findByRole('alert')).toHaveTextContent(/may or may not be open.*never has two open promotions/)
  expect(sendButton()).toBeEnabled()
})
