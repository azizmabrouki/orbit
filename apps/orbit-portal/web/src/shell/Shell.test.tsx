import { flushSync } from 'react-dom'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'
import { openAt, server, shop } from '../test/portal.tsx'

afterEach(() => {
  vi.restoreAllMocks()
  window.localStorage.clear()
})

const menu = () => screen.getByRole('navigation', { name: 'Main' })
const heading = () => screen.getByRole('heading', { level: 1 })

test.each([
  ['/', /Everything is running/, 'Applications - Orbit'],
  ['/create', 'Create application', 'Create application - Orbit'],
  ['/apps/shop/promote', 'Promote shop', 'Promote shop - Orbit'],
  ['/apps/shop/dev/overview', 'shop', 'shop dev, Overview - Orbit'],
])('shows the page of %s, with its title', async (path, name, title) => {
  openAt(path)

  expect(await screen.findByRole('heading', { level: 1, name })).toBeVisible()
  expect(document.title).toBe(title)
})

test.each([
  '/nothing',
  '/apps/shop/dev/metrics',
  '/apps/shop/dev/logs',
  '/apps/shop/dev/deployments',
  '/apps/shop/dev/configuration',
  '/apps/shop/rollback',
])('has no page at %s yet', async (path) => {
  openAt(path)

  expect(await screen.findByRole('heading', { name: 'This page does not exist.' })).toBeVisible()
  expect(document.title).toBe('Page not found - Orbit')
})

test('moves the focus to the new heading, and follows back and forward', async () => {
  // A browser renders between two listeners of its own events; jsdom does not.
  const listen = window.addEventListener.bind(window)
  vi.spyOn(window, 'addEventListener').mockImplementation((type, listener, options) => {
    const flushed = (event: Event) => flushSync(() => (listener as EventListener)(event))
    listen(type, type === 'popstate' ? flushed : listener, options)
  })
  const user = userEvent.setup()
  openAt('/')
  await screen.findByRole('heading', { level: 1, name: /Everything is running/ })
  // The first page does not take the focus.
  expect(document.body).toHaveFocus()

  await user.click(within(menu()).getByRole('link', { name: 'Create application' }))
  expect(window.location.pathname).toBe('/create')
  await waitFor(() => expect(heading()).toHaveFocus())
  expect(heading()).toHaveTextContent('Create application')

  window.history.back()
  await waitFor(() => expect(heading()).toHaveTextContent('Everything is running.'))
  expect(heading()).toHaveFocus()

  window.history.forward()
  await waitFor(() => expect(heading()).toHaveTextContent('Create application'))
  expect(heading()).toHaveFocus()
})

test('skips to the content', async () => {
  const user = userEvent.setup()
  openAt('/')

  await user.tab()
  expect(screen.getByRole('link', { name: 'Skip to content' })).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(screen.getByRole('main')).toHaveFocus()
  expect(window.location.pathname).toBe('/')
})

test.each([
  ['prod if it has one', shop, '/apps/shop/prod/overview'],
  ['else dev', { name: 'shop', team: 'web', tags: { dev: '30aad4c' } }, '/apps/shop/dev/overview'],
])('opens %s from the menu', async (_, app, address) => {
  openAt('/', server({ apps: [app] }))

  expect(await within(menu()).findByRole('link', { name: /^shop/ })).toHaveAttribute('href', address)
})

test('says in a pop-up which data sources answer', async () => {
  const user = userEvent.setup()
  const state = server()
  state.health.sources = { git: 'ready', argocd: 'unavailable', prometheus: 'not configured' }
  openAt('/', state)
  const open = await within(menu()).findByRole('button', { name: '1 source down' })

  open.focus()
  await user.keyboard('{Enter}')
  const popup = screen.getByRole('dialog', { name: 'Data sources' })
  expect(popup).toHaveFocus()
  expect(open).toHaveAttribute('aria-expanded', 'true')
  const rows = within(popup).getAllByRole('listitem').map((row) => row.textContent)
  expect(rows).toEqual([
    expect.stringMatching(/^Git.*Answers$/),
    expect.stringMatching(/^Argo CD.*No answer$/),
    expect.stringMatching(/^Prometheus.*Not set up$/),
  ])
  expect(popup).toHaveTextContent('means that the portal can read them, not that the data is fresh')

  await user.keyboard('{Escape}')
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  expect(open).toHaveFocus()
})

test('closes a pop-up on a click outside it', async () => {
  const user = userEvent.setup()
  openAt('/')
  await user.click(within(menu()).getByRole('button', { name: 'Appearance' }))
  expect(screen.getByRole('dialog', { name: 'Appearance' })).toBeVisible()

  await user.click(await screen.findByRole('heading', { level: 1 }))
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
})

test('keeps the chosen theme', async () => {
  const user = userEvent.setup()
  openAt('/')
  await user.click(within(menu()).getByRole('button', { name: 'Appearance' }))
  expect(screen.getByRole('radio', { name: 'System' })).toBeChecked()

  await user.click(screen.getByRole('radio', { name: 'Dark' }))

  expect(document.documentElement).toHaveAttribute('data-theme', 'dark')
  expect(window.localStorage.getItem('orbit.theme')).toBe('dark')
})

test('offers data sources and appearance under More on a narrow screen', async () => {
  const user = userEvent.setup()
  openAt('/')
  const bar = screen.getByRole('navigation', { name: 'Main, bottom' })

  await user.click(within(bar).getByRole('button', { name: 'More' }))

  const popup = screen.getByRole('dialog', { name: 'More' })
  expect(within(popup).getByRole('switch', { name: 'Movement' })).toBeVisible()
  expect(within(popup).getByText('Prometheus')).toBeVisible()
})

test('says that the portal does not answer, when it never did', async () => {
  const user = userEvent.setup()
  const state = server({ down: true })
  openAt('/', state)

  expect(await screen.findByRole('heading', { name: 'The portal does not answer.' })).toBeVisible()
  expect(screen.queryByRole('navigation')).not.toBeInTheDocument()

  state.down = false
  await user.click(screen.getByRole('button', { name: 'Try now' }))
  expect(await screen.findByRole('heading', { level: 1, name: /Everything is running/ })).toBeVisible()
})

test('keeps what it had when the portal stops answering', async () => {
  const user = userEvent.setup()
  const state = server()
  openAt('/', state)
  await screen.findByRole('link', { name: 'shop dev' })

  state.down = true
  await user.click(screen.getByRole('button', { name: 'Check now' }))

  expect(await screen.findByText(/The portal does not answer\. Showing data from \d\d:\d\d\./)).toBeVisible()
  expect(screen.getByRole('link', { name: 'shop dev' })).toBeVisible()
  expect(within(menu()).getByRole('button', { name: 'No connection' })).toBeVisible()
})
