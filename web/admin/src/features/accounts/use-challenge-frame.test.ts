import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { json, stubFetch } from '@/test/utils'
import { FRAME_INTERVAL, FRAME_RETRY_DELAY, MAX_FRAME_ERRORS, useChallengeFrame } from './use-challenge-frame'

const PATH = '/accounts/a1/challenge/frame'

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('useChallengeFrame', () => {
  it('requests the next frame only after the previous one loads', () => {
    stubFetch({})
    const { result } = renderHook(() => useChallengeFrame(PATH))
    const first = result.current.src
    expect(first).toContain(`/admin/api${PATH}?t=`)

    act(() => vi.advanceTimersByTime(FRAME_INTERVAL * 10))
    expect(result.current.src).toBe(first)

    act(() => result.current.onLoad())
    act(() => vi.advanceTimersByTime(FRAME_INTERVAL - 1))
    expect(result.current.src).toBe(first)
    act(() => vi.advanceTimersByTime(1))
    expect(result.current.src).not.toBe(first)
  })

  it('backs off after failures, checks the session once and stops when closed', async () => {
    const { calls } = stubFetch({ 'GET /admin/api/session': () => json(200, { username: 'a', role: 'admin', csrf: 'c' }) })
    const { result } = renderHook(() => useChallengeFrame(PATH))

    for (let failure = 1; failure < MAX_FRAME_ERRORS; failure++) {
      const before = result.current.src
      act(() => result.current.onError())
      act(() => vi.advanceTimersByTime(FRAME_RETRY_DELAY * 2 ** (failure - 1)))
      expect(result.current.src).not.toBe(before)
      expect(result.current.closed).toBe(false)
    }
    const last = result.current.src
    act(() => result.current.onError())
    expect(result.current.closed).toBe(true)
    await act(() => vi.advanceTimersByTimeAsync(60_000))
    expect(result.current.src).toBe(last)
    expect(calls()).toEqual(['GET /admin/api/session'])

    act(() => result.current.reconnect())
    expect(result.current.closed).toBe(false)
    act(() => vi.advanceTimersByTime(0))
    expect(result.current.src).not.toBe(last)
  })

  it('resets the failure count once a frame loads', () => {
    stubFetch({ 'GET /admin/api/session': () => json(200, {}) })
    const { result } = renderHook(() => useChallengeFrame(PATH))
    for (let i = 0; i < MAX_FRAME_ERRORS - 1; i++) act(() => result.current.onError())
    act(() => result.current.onLoad())
    act(() => result.current.onError())
    expect(result.current.closed).toBe(false)
  })
})
