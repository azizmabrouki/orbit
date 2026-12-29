import { act, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { Page } from './Page.tsx'
import { refreshInterval } from './signals.ts'

// Only the network, the clock and the page's visibility are faked.
const fetchMock = vi.fn<typeof fetch>()
let answerSignals: () => Promise<Response>
let visibility: DocumentVisibilityState

const apps = [
  { name: 'shop', team: 'web', tags: { dev: '2d758b8', prod: '4fac383' } },
  { name: 'blog', team: 'web', tags: { dev: '30aad4c' } },
]
const grafana = 'http://grafana.localhost'

function ready(requestsPerSecond: number) {
  const signals = { ready: 1, wanted: 1, traffic: 'measured', requestsPerSecond, errorShare: 0 }
  return () =>
    Promise.resolve(
      Response.json({ status: 'ready', grafana, time: '2026-12-29T01:02:03Z', apps: { shop: { dev: signals } } }),
    )
}

beforeEach(() => {
  vi.useFakeTimers()
  visibility = 'visible'
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility)
  fetchMock.mockReset()
  fetchMock.mockImplementation((url) => {
    if (url === '/api/signals') {
      return answerSignals()
    }
    return Promise.resolve(Response.json(url === '/api/apps' ? { apps } : { status: 'not configured' }))
  })
  vi.stubGlobal('fetch', fetchMock)
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

const reads = () => fetchMock.mock.calls.filter(([url]) => url === '/api/signals').length
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

async function show(state: DocumentVisibilityState) {
  visibility = state
  document.dispatchEvent(new Event('visibilitychange'))
  await pass(0)
}

test('shows the numbers and when they were read', async () => {
  answerSignals = ready(4)
  render(<Page />)
  await pass(0)

  expect(screen.getByText('4 req/s')).toBeVisible()
  const time = screen.getByText(new Date('2026-12-29T01:02:03Z').toLocaleTimeString())
  expect(time).toHaveAttribute('datetime', '2026-12-29T01:02:03Z')
})

test('shows the applications without waiting for the signals', async () => {
  answerSignals = () => new Promise(() => {}) // never answers
  render(<Page />)
  await pass(0)

  expect(screen.getByRole('heading', { name: 'shop' })).toBeVisible()
  expect(screen.getByText('Loading signals…')).toBeVisible()
  await pass(3 * refreshInterval)
  expect(reads()).toBe(1) // no second request behind the first
})

test('reads them again every 30 seconds, and only while the page is visible', async () => {
  answerSignals = ready(4)
  render(<Page />)
  await pass(0)
  expect(reads()).toBe(1)

  answerSignals = ready(7)
  await pass(refreshInterval - 1)
  expect(reads()).toBe(1)
  await pass(1)
  expect(reads()).toBe(2)
  expect(screen.getByText('7 req/s')).toBeVisible()

  await show('hidden')
  await pass(10 * refreshInterval)
  expect(reads()).toBe(2)

  await show('visible') // at once, then every 30 seconds again
  expect(reads()).toBe(3)
  await pass(refreshInterval)
  expect(reads()).toBe(4)
})

test('stops when the page is left', async () => {
  answerSignals = ready(4)
  const { unmount } = render(<Page />)
  await pass(0)
  unmount()
  await pass(2 * refreshInterval)
  expect(reads()).toBe(1)
})

const unavailable = () => Promise.resolve(Response.json({ status: 'unavailable', grafana }))

test.each([
  ['Prometheus does not answer', unavailable],
  ['the server fails', () => Promise.resolve(Response.json({}, { status: 500 }))],
  ['the server cannot be reached', () => Promise.reject(new TypeError('Failed to fetch'))],
])('says it once when %s, keeps the rest, and recovers by itself', async (_, failure) => {
  answerSignals = ready(4)
  render(<Page />)
  await pass(0)

  answerSignals = failure
  await pass(refreshInterval)
  expect(screen.getAllByText(/unavailable: Prometheus/)).toHaveLength(1)
  expect(screen.queryByText(/req\/s/)).not.toBeInTheDocument() // no old numbers
  expect(screen.queryByText('No data')).not.toBeInTheDocument()
  expect(screen.getByText('2d758b8')).toBeVisible()
  expect(screen.getAllByRole('link', { name: /^Open dashboard/ })).toHaveLength(3)

  answerSignals = ready(5)
  await pass(refreshInterval)
  expect(screen.getByText('5 req/s')).toBeVisible()
  expect(screen.queryByText(/unavailable: Prometheus/)).not.toBeInTheDocument()
})

test('says that the portal has no Prometheus, and links nowhere', async () => {
  answerSignals = () => Promise.resolve(Response.json({ status: 'not configured' }))
  render(<Page />)
  await pass(0)

  expect(screen.getByText(/not connected to Prometheus/)).toBeVisible()
  expect(screen.queryByRole('link')).not.toBeInTheDocument()
})
