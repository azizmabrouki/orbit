import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, test } from 'vitest'
import type { App, EnvStatus, SelfService } from '../api/client.ts'
import { answer, openAt, posts, server, shop, type Server } from '../test/portal.tsx'

const pullRequest = 'https://github.com/octo/orbit/pull/7'
const opened = answer({ number: 7, url: pullRequest }, 201)
const synced = { sync: 'Synced', health: 'Healthy' }
const address = '/apps/shop/promote'

const sendButton = () => screen.getByRole('button', { name: 'Open pull request' })

/** The question, as the page asks it. */
const question = () => screen.getByText(/Prod has the tag/).closest('.form')!

async function openPromotion(state: Server = server()) {
  const user = userEvent.setup()
  openAt(address, state)
  await screen.findByRole('button', { name: 'Open pull request' })
  return user
}

const sentTags = () =>
  posts().map(([url, body]) => {
    expect(url).toBe('/api/apps/shop/promote')
    return (body as { tag: string }).tag
  })

test.each<[string, App, SelfService, string | RegExp]>([
  ['the tags are the same', { ...shop, tags: { dev: '30aad4c', prod: '30aad4c' } }, 'ready', 'dev and prod have the same tag.'],
  ['there is no dev', { ...shop, tags: { prod: '30aad4c' } }, 'ready', 'shop has no dev environment.'],
  ['the portal has no GitHub access', shop, 'not configured', 'This portal has no access to GitHub configured.'],
  ['GitHub refuses the portal', shop, 'unavailable', 'The portal cannot get access to GitHub.'],
])('offers nothing when %s, and says why', async (_, app, selfService, reason) => {
  openAt(address, server({ apps: [app], selfService }))

  expect(await screen.findByText(reason)).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Open pull request' })).not.toBeInTheDocument()
})

test('says that there is no prod to promote to', async () => {
  openAt(address, server({ apps: [{ ...shop, tags: { dev: '30aad4c' } }] }))

  expect(await screen.findByRole('heading', { name: 'shop has no prod environment.' })).toBeVisible()
})

test('shows the error of an application that cannot be read', async () => {
  openAt(address, server({ apps: [{ ...shop, error: 'shop/env/prod.yaml: bad YAML' }] }))

  expect(await screen.findByText('shop/env/prod.yaml: bad YAML')).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Open pull request' })).not.toBeInTheDocument()
})

test('shows both tags and sends nothing before it is confirmed', async () => {
  const user = await openPromotion()

  expect(question()).toHaveTextContent('Prod has the tag 4fac383. It will get 30aad4c')
  expect(question()).toHaveTextContent(/can be a few minutes behind Git/)
  expect(question()).not.toHaveTextContent(/Warning/)

  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(window.location.pathname).toBe('/apps/shop/prod/overview')
  expect(posts()).toEqual([])
})

test.each<[string, EnvStatus | null, string]>([
  ['is not Synced', { sync: 'OutOfSync', health: 'Healthy' }, 'dev is OutOfSync · Healthy'],
  ['is not Healthy', { sync: 'Synced', health: 'Degraded' }, 'dev is Synced · Degraded'],
  ['has no health yet', { sync: 'Synced', health: '' }, 'dev is Synced · Unknown'],
  ['has an unknown status', null, 'the live status of dev is unknown'],
])('warns when dev %s, and still lets it be sent', async (_, status, reason) => {
  await openPromotion(server({ apps: [{ ...shop, status: status ? { dev: status } : {} }] }))

  expect(within(question() as HTMLElement).getByText('Warning:')).toBeVisible()
  expect(question()).toHaveTextContent(`Warning: ${reason}`)
  expect(sendButton()).toBeEnabled()
})

test('sends the tag shown and links the pull request', async () => {
  const user = await openPromotion(server({ posts: [opened], apps: [{ ...shop, status: { dev: synced } }] }))
  await user.click(sendButton())

  const link = await screen.findByRole('link', { name: 'Pull request #7' })
  expect(link).toHaveAttribute('href', pullRequest)
  const outcome = link.closest('.outcome')!
  expect(outcome).toHaveTextContent(/promote shop is open.*person merges it.*30aad4c to prod/)
  expect(outcome).toHaveFocus()
  expect(sentTags()).toEqual(['30aad4c'])
  expect(screen.queryByRole('button', { name: 'Open pull request' })).not.toBeInTheDocument()
})

test('sends one request while it waits', async () => {
  let done: (response: Response) => void = () => {}
  const user = await openPromotion(server({ posts: [() => new Promise<Response>((resolve) => (done = resolve))] }))
  await user.click(sendButton())

  const waiting = screen.getByRole('button', { name: 'Opening the pull request…' })
  expect(waiting).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled()
  await user.click(waiting)
  expect(posts()).toHaveLength(1)

  done(Response.json({ number: 7, url: pullRequest }, { status: 201 }))
  expect(await screen.findByRole('link', { name: 'Pull request #7' })).toBeVisible()
})

test('shows a newer dev tag, and sends it only when it is confirmed', async () => {
  const error = 'dev now has the tag abcdef1, no longer 30aad4c'
  const user = await openPromotion(server({ posts: [answer({ error, tag: 'abcdef1' }, 409), opened] }))
  await user.click(sendButton())

  expect(await screen.findByRole('alert')).toHaveTextContent(error)
  expect(question()).toHaveTextContent('Prod has the tag 4fac383. It will get abcdef1')
  // What is known about dev is not about that tag.
  expect(question()).toHaveTextContent(/Warning: dev changed to abcdef1 after this page was loaded/)
  expect(sentTags()).toEqual(['30aad4c'])

  await user.click(sendButton())
  const link = await screen.findByRole('link', { name: 'Pull request #7' })
  expect(link.closest('.outcome')).toHaveTextContent('abcdef1 to prod')
  expect(sentTags()).toEqual(['30aad4c', 'abcdef1'])
})

test.each([
  ['a promotion is already open', 409, { error: 'a pull request is already open', url: pullRequest }, 'already open'],
  ['self-service stopped working', 503, { error: 'self-service is unavailable' }, 'self-service is unavailable'],
  ['a value is refused', 400, { error: 'x', fields: { tag: 'must be a Git commit SHA' } }, 'the tag must be a Git commit SHA'],
])('says why nothing was opened when %s', async (_, status, body, expected) => {
  const user = await openPromotion(server({ posts: [answer(body, status)] }))
  await user.click(sendButton())

  const alert = await screen.findByRole('alert')
  expect(alert).toHaveTextContent(expected)
  expect(alert).toHaveFocus()
  expect(sendButton()).toBeEnabled()
})

test.each([
  ['the connection fails', () => Promise.reject(new TypeError('Failed to fetch'))],
  ['a proxy answers', () => Promise.resolve(new Response('Bad Gateway', { status: 502 }))],
])('does not claim that nothing happened when %s', async (_, failure) => {
  const user = await openPromotion(server({ posts: [failure] }))
  await user.click(sendButton())

  expect(await screen.findByRole('alert')).toHaveTextContent(/may or may not be open.*never has two open promotions/)
  expect(sendButton()).toBeEnabled()
})
