import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, test, vi } from 'vitest'
import { CreateApp } from './CreateApp.tsx'

// Only the network is faked: api.ts and the form run for real.
const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

const pullRequest = 'https://github.com/octo/orbit/pull/7'

/** Renders with self-service ready, opens the form and fills the required fields. */
async function openAndFill() {
  const user = userEvent.setup()
  fetchMock.mockResolvedValueOnce(Response.json({ status: 'ready' }))
  render(<CreateApp />)
  await user.click(await screen.findByRole('button', { name: 'Create application' }))
  await user.type(screen.getByLabelText('Name'), 'hello-orbit')
  await user.type(screen.getByLabelText('Team'), 'platform')
  await user.type(screen.getByLabelText('Image'), 'ghcr.io/octo/hello')
  await user.type(screen.getByLabelText('Tag'), '30aad4c')
  return user
}

function submitButton() {
  return screen.getByRole('button', { name: 'Open pull request' })
}

/** What the form sent in its last request. */
function sentBody() {
  const [url, init] = fetchMock.mock.lastCall!
  expect(url).toBe('/api/apps')
  expect(init).toMatchObject({ method: 'POST', headers: { 'Content-Type': 'application/json' } })
  return JSON.parse(String(init!.body))
}

test.each([
  ['not configured', /has no access to GitHub configured/],
  ['unavailable', /cannot get access to GitHub/],
])('says why, and offers no form, when self-service is %s', async (status, reason) => {
  fetchMock.mockResolvedValue(Response.json({ status }))
  render(<CreateApp />)

  expect(await screen.findByText(reason)).toBeVisible()
  expect(screen.queryByRole('button')).not.toBeInTheDocument()
  expect(screen.queryByLabelText('Name')).not.toBeInTheDocument()
})

test('offers no form when the state cannot be read', async () => {
  fetchMock.mockResolvedValue(Response.json({}, { status: 500 }))
  render(<CreateApp />)

  expect(await screen.findByText(/cannot get access to GitHub/)).toBeVisible()
  expect(screen.queryByRole('button')).not.toBeInTheDocument()
})

test('offers nothing until the state is known', () => {
  fetchMock.mockReturnValue(new Promise(() => {})) // never answers
  const { container } = render(<CreateApp />)

  expect(container).toBeEmptyDOMElement()
})

test('opens the form with the defaults, and keeps what was typed when closed', async () => {
  const user = await openAndFill()

  expect(screen.getByLabelText('Port')).toHaveValue('8080')
  expect(screen.getByLabelText('Size')).toHaveValue('small')
  expect(screen.getByLabelText('Reachable from outside the cluster')).not.toBeChecked()
  expect(screen.getByLabelText('Name')).toHaveAccessibleDescription(/at most 40 characters/)

  const toggle = screen.getByRole('button', { name: 'Create application' })
  expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await user.click(toggle)
  expect(toggle).toHaveAttribute('aria-expanded', 'false')
  expect(screen.getByLabelText('Name')).not.toBeVisible()
  await user.click(toggle)
  expect(screen.getByLabelText('Name')).toHaveValue('hello-orbit')
})

test('sends the values and shows the pull request', async () => {
  const user = await openAndFill()
  await user.clear(screen.getByLabelText('Port'))
  await user.type(screen.getByLabelText('Port'), ' 3000 ')
  await user.selectOptions(screen.getByLabelText('Size'), 'medium')
  await user.click(screen.getByLabelText('Reachable from outside the cluster'))
  fetchMock.mockResolvedValueOnce(Response.json({ number: 7, url: pullRequest }, { status: 201 }))
  await user.click(submitButton())

  expect(await screen.findByRole('link', { name: 'Pull request #7' })).toHaveAttribute('href', pullRequest)
  expect(screen.getByRole('status')).toHaveTextContent(/person merges it.*dev within about 3 minutes/)
  expect(screen.getByRole('status')).toHaveFocus()
  expect(sentBody()).toEqual({
    name: 'hello-orbit',
    team: 'platform',
    image: 'ghcr.io/octo/hello',
    tag: '30aad4c',
    port: 3000,
    size: 'medium',
    route: true,
  })

  await user.click(screen.getByRole('button', { name: 'Create another' }))
  expect(screen.getByLabelText('Name')).toHaveValue('')
  expect(screen.getByLabelText('Name')).toHaveFocus()
})

test('sends one request while it waits', async () => {
  const user = await openAndFill()
  let answer: (response: Response) => void = () => {}
  fetchMock.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)))
  await user.click(submitButton())

  expect(screen.getByRole('button', { name: 'Opening the pull request…' })).toBeDisabled()
  await user.type(screen.getByLabelText('Name'), '{Enter}')
  expect(fetchMock).toHaveBeenCalledTimes(2) // the state, and one request

  answer(Response.json({ number: 7, url: pullRequest }, { status: 201 }))
  expect(await screen.findByRole('link', { name: 'Pull request #7' })).toBeVisible()
})

test('shows each error next to its field and moves to the first', async () => {
  const user = await openAndFill()
  await user.clear(screen.getByLabelText('Port'))
  await user.type(screen.getByLabelText('Port'), 'http')
  const fields = { port: 'must be a whole number', team: 'is required' }
  fetchMock.mockResolvedValueOnce(Response.json({ error: 'some fields are not valid', fields }, { status: 400 }))
  await user.click(submitButton())

  const team = screen.getByLabelText('Team')
  await waitFor(() => expect(team).toHaveFocus())
  expect(team).toBeInvalid()
  expect(team).toHaveAccessibleDescription(/^Team is required\./)
  expect(screen.getByLabelText('Port')).toHaveAccessibleDescription(/^Port must be a whole number\./)
  expect(screen.getByLabelText('Name')).toBeValid()
  expect(screen.getByLabelText('Name')).toHaveValue('hello-orbit')
  // Not a number: sent as typed, for the server to refuse.
  expect(sentBody().port).toBe('http')

  // Corrected and sent again, the errors are gone.
  fetchMock.mockResolvedValueOnce(Response.json({ number: 7, url: pullRequest }, { status: 201 }))
  await user.click(submitButton())
  expect(await screen.findByRole('link', { name: 'Pull request #7' })).toBeVisible()
  expect(screen.queryByText(/Team is required/)).not.toBeInTheDocument()
})

test('links the pull request that already exists', async () => {
  const user = await openAndFill()
  const error = 'a pull request for this application is already open'
  fetchMock.mockResolvedValueOnce(Response.json({ error, url: pullRequest }, { status: 409 }))
  await user.click(submitButton())

  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent(error)
  expect(alert).toHaveFocus()
  expect(screen.getByRole('link', { name: 'See the pull request' })).toHaveAttribute('href', pullRequest)
  expect(submitButton()).toBeEnabled()
})

test('says that the application exists, without a link', async () => {
  const user = await openAndFill()
  fetchMock.mockResolvedValueOnce(
    Response.json({ error: 'the application hello-orbit already exists' }, { status: 409 }),
  )
  await user.click(submitButton())

  expect(await screen.findByRole('alert')).toHaveTextContent('the application hello-orbit already exists')
  expect(screen.queryByRole('link')).not.toBeInTheDocument()
})

test('says that self-service stopped working, and keeps the values', async () => {
  const user = await openAndFill()
  const error = 'self-service is unavailable: GitHub gave the portal no access'
  fetchMock.mockResolvedValueOnce(Response.json({ error, status: 'unavailable' }, { status: 503 }))
  await user.click(submitButton())

  expect(await screen.findByRole('alert')).toHaveTextContent(error)
  expect(screen.getByLabelText('Name')).toHaveValue('hello-orbit')
})

test.each([
  ['the connection fails', () => Promise.reject(new TypeError('Failed to fetch'))],
  ['a proxy answers', () => Promise.resolve(new Response('Bad Gateway', { status: 502 }))],
])('does not claim that nothing happened when %s', async (_, answer) => {
  const user = await openAndFill()
  fetchMock.mockImplementationOnce(answer)
  await user.click(submitButton())

  expect(await screen.findByRole('alert')).toHaveTextContent(/may or may not be open/)
  expect(submitButton()).toBeEnabled()
})
