import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import { answer, openAt, posts, server, type Server } from '../test/portal.tsx'

const pullRequest = 'https://github.com/octo/orbit/pull/7'
const opened = answer({ number: 7, url: pullRequest }, 201)

/** Opens the form and fills the required fields. */
async function openAndFill(state: Server) {
  const user = userEvent.setup()
  openAt('/create', state)
  await user.type(await screen.findByLabelText('Name'), 'hello-orbit')
  await user.type(screen.getByLabelText('Team'), 'platform')
  await user.type(screen.getByLabelText('Image'), 'ghcr.io/octo/hello')
  await user.type(screen.getByLabelText('Tag'), '30aad4c')
  return user
}

const submitButton = () => screen.getByRole('button', { name: 'Open pull request' })

test.each([
  ['not configured', /has no access to GitHub configured/],
  ['unavailable', /cannot get access to GitHub/],
] as const)('says why, and offers no form, when self-service is %s', async (selfService, reason) => {
  openAt('/create', server({ selfService }))

  expect(await screen.findByText(reason)).toBeVisible()
  expect(screen.queryByLabelText('Name')).not.toBeInTheDocument()
})

test('sends the values, with the defaults changed, and shows the pull request', async () => {
  const state = server({ posts: [opened] })
  const user = await openAndFill(state)
  expect(screen.getByLabelText('Port')).toHaveValue('8080')
  expect(screen.getByLabelText('Size')).toHaveValue('small')
  expect(screen.getByLabelText('Reachable from outside the cluster')).not.toBeChecked()
  expect(screen.getByLabelText('Name')).toHaveAccessibleDescription(/at most 40 characters/)

  await user.clear(screen.getByLabelText('Port'))
  await user.type(screen.getByLabelText('Port'), ' 3000 ')
  await user.selectOptions(screen.getByLabelText('Size'), 'medium')
  await user.click(screen.getByLabelText('Reachable from outside the cluster'))
  await user.click(submitButton())

  const link = await screen.findByRole('link', { name: 'Pull request #7' })
  expect(link).toHaveAttribute('href', pullRequest)
  const outcome = link.closest('.outcome')!
  expect(outcome).toHaveTextContent(/person merges it.*dev within about 3 minutes/)
  expect(outcome).toHaveFocus()
  expect(posts()).toEqual([
    [
      '/api/apps',
      { name: 'hello-orbit', team: 'platform', image: 'ghcr.io/octo/hello', tag: '30aad4c', port: 3000, size: 'medium', route: true },
    ],
  ])

  await user.click(screen.getByRole('button', { name: 'Create another' }))
  expect(screen.getByLabelText('Name')).toHaveValue('')
  expect(screen.getByLabelText('Name')).toHaveFocus()
})

test('sends one request while it waits', async () => {
  let done: (response: Response) => void = () => {}
  const state = server({ posts: [() => new Promise<Response>((resolve) => (done = resolve))] })
  const user = await openAndFill(state)
  await user.click(submitButton())

  expect(screen.getByRole('button', { name: 'Opening the pull request…' })).toBeDisabled()
  await user.type(screen.getByLabelText('Name'), '{Enter}')
  expect(posts()).toHaveLength(1)

  done(Response.json({ number: 7, url: pullRequest }, { status: 201 }))
  expect(await screen.findByRole('link', { name: 'Pull request #7' })).toBeVisible()
})

test('shows each error next to its field and moves to the first', async () => {
  const fields = { port: 'must be a whole number', team: 'is required' }
  const state = server({ posts: [answer({ error: 'some fields are not valid', fields }, 400), opened] })
  const user = await openAndFill(state)
  await user.clear(screen.getByLabelText('Port'))
  await user.type(screen.getByLabelText('Port'), 'http')
  await user.click(submitButton())

  const team = screen.getByLabelText('Team')
  await waitFor(() => expect(team).toHaveFocus())
  expect(team).toBeInvalid()
  expect(team).toHaveAccessibleDescription(/^Team is required\./)
  expect(screen.getByLabelText('Port')).toHaveAccessibleDescription(/^Port must be a whole number\./)
  expect(screen.getByLabelText('Name')).toBeValid()
  expect(screen.getByLabelText('Name')).toHaveValue('hello-orbit')
  // Not a number: sent as typed, for the server to refuse.
  expect(posts()[0]![1]).toMatchObject({ port: 'http' })

  await user.click(submitButton())
  expect(await screen.findByRole('link', { name: 'Pull request #7' })).toBeVisible()
  expect(screen.queryByText(/Team is required/)).not.toBeInTheDocument()
})

test.each([
  ['a pull request is already open', 409, { url: pullRequest }],
  ['the application hello-orbit already exists', 409, {}],
  ['self-service is unavailable: GitHub gave the portal no access', 503, { status: 'unavailable' }],
])('says why nothing was opened: %s', async (error, status, more) => {
  const state = server({ posts: [answer({ error, ...more }, status)] })
  const user = await openAndFill(state)
  await user.click(submitButton())

  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent(error)
  expect(alert).toHaveFocus()
  expect(within(alert).queryByRole('link', { name: 'See the pull request' }) !== null).toBe('url' in more)
  expect(screen.getByLabelText('Name')).toHaveValue('hello-orbit')
  expect(submitButton()).toBeEnabled()
})

test.each([
  ['the connection fails', () => Promise.reject(new TypeError('Failed to fetch'))],
  ['a proxy answers', () => Promise.resolve(new Response('Bad Gateway', { status: 502 }))],
])('does not claim that nothing happened when %s', async (_, failure) => {
  const user = await openAndFill(server({ posts: [failure] }))
  await user.click(submitButton())

  expect(await screen.findByRole('alert')).toHaveTextContent(/may or may not be open/)
  expect(submitButton()).toBeEnabled()
})
