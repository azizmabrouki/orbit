import { render, screen } from '@testing-library/react'
import { expect, test } from 'vitest'
import { AppCard } from './AppCard.tsx'

test('shows both tags and says when they differ', () => {
  render(<AppCard app={{ name: 'shop', team: 'web', tags: { dev: '2d758b8', prod: '4fac383' } }} />)

  expect(screen.getByRole('heading', { name: 'shop' })).toBeVisible()
  expect(screen.getByText('Team web')).toBeVisible()
  expect(screen.getByText('2d758b8')).toBeVisible()
  expect(screen.getByText('4fac383')).toBeVisible()
  expect(screen.getByText('Different tags in dev and prod')).toBeVisible()
})

test('says when both environments have the same tag', () => {
  render(<AppCard app={{ name: 'shop', team: 'web', tags: { dev: '2d758b8', prod: '2d758b8' } }} />)

  expect(screen.getByText('Same tag in dev and prod')).toBeVisible()
})

test('says when an environment is not configured, and compares nothing', () => {
  render(<AppCard app={{ name: 'shop', team: 'web', tags: { dev: '2d758b8' } }} />)

  expect(screen.getByText('Not configured')).toBeVisible()
  expect(screen.queryByText(/in dev and prod/)).not.toBeInTheDocument()
})

test('shows why an application cannot be read, and no tags', () => {
  render(<AppCard app={{ name: 'shop', team: '', tags: {}, error: 'shop/orbit.yaml: bad YAML' }} />)

  expect(screen.getByText(/shop\/orbit\.yaml: bad YAML/)).toBeVisible()
  expect(screen.queryByText('Not configured')).not.toBeInTheDocument()
})

test('does not show an environment other than dev and prod', () => {
  render(<AppCard app={{ name: 'shop', team: 'web', tags: { dev: '2d758b8', preview: 'aaaaaaa' } }} />)

  expect(screen.getByText('2d758b8')).toBeVisible()
  expect(screen.queryByText('aaaaaaa')).not.toBeInTheDocument()
  expect(screen.queryByText('preview')).not.toBeInTheDocument()
})
