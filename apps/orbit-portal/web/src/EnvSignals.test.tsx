import { render, screen, within } from '@testing-library/react'
import { expect, test } from 'vitest'
import type { EnvSignals as Signals } from './api.ts'
import { AppCard } from './AppCard.tsx'

const app = { name: 'shop', team: 'web', tags: { dev: '2d758b8', prod: '4fac383' } }
const MiB = 1024 ** 2

const healthy: Signals = {
  ready: 2,
  wanted: 2,
  traffic: 'measured',
  requestsPerSecond: 4.633,
  errorShare: 0,
  p95Seconds: 0.002286,
  memory: { container: 'app', usedBytes: 9.4 * MiB, limitBytes: 128 * MiB },
}

/** Renders the card with these signals in dev, and returns its text by name. */
function numbers(signals: Signals): Record<string, string> {
  const { container } = render(<AppCard app={app} signals={{ dev: signals }} />)
  const rows = container.querySelectorAll('.signals > div')
  return Object.fromEntries(
    [...rows].map((row) => [row.querySelector('dt')!.textContent, row.querySelector('dd')!.textContent]),
  )
}

test('shows every number with its unit', () => {
  expect(numbers(healthy)).toEqual({
    Ready: '2 of 2',
    Requests: '4.6 req/s',
    '5xx': '0 %',
    'p95 latency': '2.3 ms',
    Memory: '9 of 128 MiB',
  })
})

test.each<[string, Partial<Signals>, Record<string, string>]>([
  ['a little traffic', { requestsPerSecond: 0.0083 }, { Requests: '0.0083 req/s' }],
  ['much traffic', { requestsPerSecond: 1234.5 }, { Requests: '1,235 req/s' }],
  ['a few errors', { errorShare: 0.0004 }, { '5xx': '< 0.1 %' }],
  ['some errors', { errorShare: 0.0123 }, { '5xx': '1.2 %' }],
  ['almost only errors', { errorShare: 0.9999 }, { '5xx': '99.9 %' }],
  ['only errors', { errorShare: 1 }, { '5xx': '100 %' }],
  ['a slow application', { p95Seconds: 2.51 }, { 'p95 latency': '2.5 s' }],
  ['no percentile', { p95Seconds: undefined }, { 'p95 latency': 'No data' }],
  ['no replica', { ready: 0 }, { Ready: '0 of 2' }],
  ['another container', { memory: { container: 'git-sync', usedBytes: 7 * MiB, limitBytes: 64 * MiB } }, { 'Memory (git-sync)': '7 of 64 MiB' }],
])('shows %s', (_, signals, want) => {
  expect(numbers({ ...healthy, ...signals })).toMatchObject(want)
})

test.each<[Signals['traffic'], string]>([
  ['none', 'No traffic'],
  ['no route', 'No route'],
  ['unknown', 'No data'],
])('says it, and shows no 0, when the traffic is: %s', (traffic, want) => {
  expect(numbers({ traffic })).toEqual({ Ready: 'No data', Requests: want, Memory: 'No data' })
})

test('makes a problem stand out, and only that', () => {
  const { container } = render(
    <AppCard app={app} signals={{ dev: { ...healthy, ready: 1, errorShare: 0.5 }, prod: healthy }} />,
  )
  const marked = [...container.querySelectorAll('.signals .attention')].map((e) => e.textContent)
  expect(marked).toEqual(['1 of 2', '50 %'])
})

test('marks memory that is nearly at its limit', () => {
  render(
    <AppCard app={app} signals={{ dev: { traffic: 'none', memory: { container: 'app', usedBytes: 116 * MiB, limitBytes: 128 * MiB } } }} />,
  )
  expect(screen.getByText('116 of 128 MiB')).toHaveClass('attention')
})

test('links each environment to its dashboard, in a new tab without an opener', () => {
  render(<AppCard app={app} grafana="http://grafana.localhost" />)

  const link = screen.getByRole('link', { name: 'Open dashboard: shop prod' })
  expect(link).toHaveAttribute(
    'href',
    'http://grafana.localhost/d/orbit-application?var-application=shop&var-environment=prod',
  )
  expect(link).toHaveAttribute('target', '_blank')
  expect(link.getAttribute('rel')).toContain('noopener')
  expect(screen.getAllByRole('link')).toHaveLength(2)
})

test('has no link without an address for Grafana', () => {
  render(<AppCard app={app} signals={{ dev: healthy, prod: healthy }} />)

  expect(screen.queryByRole('link')).not.toBeInTheDocument()
})

test('shows nothing for an environment that is not configured', () => {
  render(
    <AppCard
      app={{ ...app, tags: { dev: '2d758b8' } }}
      signals={{ dev: healthy, prod: healthy }}
      grafana="http://grafana.localhost"
    />,
  )
  const prod = screen.getByText('prod').parentElement!
  expect(within(prod).getByText('Not configured')).toBeVisible()
  expect(within(prod).queryByText('Ready')).not.toBeInTheDocument()
  expect(within(prod).queryByRole('link')).not.toBeInTheDocument()
})
