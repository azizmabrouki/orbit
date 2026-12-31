import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, expect, test, vi } from 'vitest'
import { refreshInterval, usePolled } from './usePolled.ts'

let visible = true

beforeEach(() => {
  visible = true
  vi.useFakeTimers()
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => (visible ? 'visible' : 'hidden'))
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

function show(hidden: boolean) {
  visible = !hidden
  return act(async () => {
    document.dispatchEvent(new Event('visibilitychange'))
  })
}

test('asks again 30 seconds after each answer, and only while the page is visible', async () => {
  const request = vi.fn(async () => 'answer')
  const { unmount } = renderHook(() => usePolled(request))
  await wait(0)
  expect(request).toHaveBeenCalledTimes(1)
  await wait(refreshInterval)
  expect(request).toHaveBeenCalledTimes(2)

  await show(true)
  await wait(refreshInterval * 3)
  expect(request).toHaveBeenCalledTimes(2)
  await show(false)
  expect(request).toHaveBeenCalledTimes(3)

  unmount()
  await wait(refreshInterval * 3)
  expect(request).toHaveBeenCalledTimes(3)
})

test('keeps the last answer while requests fail, and recovers by itself', async () => {
  const request = vi.fn<() => Promise<string>>(async () => 'first')
  const { result } = renderHook(() => usePolled(request))
  await wait(0)

  request.mockRejectedValueOnce(new TypeError('Failed to fetch'))
  await wait(refreshInterval)
  expect(result.current).toMatchObject({ data: 'first', failed: true })

  request.mockResolvedValueOnce('second')
  await wait(refreshInterval)
  expect(result.current).toMatchObject({ data: 'second', failed: false })
})

test('never runs two requests at once', async () => {
  const request = vi.fn(() => new Promise<string>(() => {}))
  const { result } = renderHook(() => usePolled(request))

  act(() => result.current.refresh())
  await wait(refreshInterval * 3)

  expect(request).toHaveBeenCalledTimes(1)
})
