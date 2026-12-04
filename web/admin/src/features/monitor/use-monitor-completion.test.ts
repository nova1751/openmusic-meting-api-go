import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { MonitorStatus } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { useMonitorCompletion } from './use-monitor-completion'

const status = (checking: boolean, checkCount = 0): MonitorStatus => ({ checking, lastCheckAt: null, checkCount, errorCount: 0 })

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('useMonitorCompletion', () => {
  it('refreshes events and accounts when a check finishes', async () => {
    const replies = [true, false, false]
    stubFetch({ 'GET /admin/api/monitor/status': () => json(200, status(replies.shift() ?? false)) })
    const client = createTestQueryClient()
    const invalidate = vi.spyOn(client, 'invalidateQueries')
    renderHook(() => useMonitorCompletion(), { wrapper: wrapperFor(client) })
    await waitFor(() => expect(client.getQueryData<MonitorStatus>(keys.monitorStatus)?.checking).toBe(true))
    expect(invalidate).not.toHaveBeenCalled()

    await act(() => client.refetchQueries({ queryKey: keys.monitorStatus }))
    await waitFor(() => expect(invalidate).toHaveBeenCalledTimes(2))
    expect(invalidate).toHaveBeenCalledWith({ queryKey: keys.monitorEvents })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: keys.accounts })

    // Staying idle does not refresh again.
    await act(() => client.refetchQueries({ queryKey: keys.monitorStatus }))
    expect(invalidate).toHaveBeenCalledTimes(2)
  })

  it('refreshes when a short check started and finished between two polls', async () => {
    const replies = [status(false, 3), status(false, 4), status(false, 4)]
    stubFetch({ 'GET /admin/api/monitor/status': () => json(200, replies.shift() ?? status(false, 4)) })
    const client = createTestQueryClient()
    const invalidate = vi.spyOn(client, 'invalidateQueries')
    renderHook(() => useMonitorCompletion(), { wrapper: wrapperFor(client) })
    await waitFor(() => expect(client.getQueryData<MonitorStatus>(keys.monitorStatus)?.checkCount).toBe(3))
    await act(() => client.refetchQueries({ queryKey: keys.monitorStatus }))
    await waitFor(() => expect(invalidate).toHaveBeenCalledTimes(2))
    await act(() => client.refetchQueries({ queryKey: keys.monitorStatus }))
    expect(invalidate).toHaveBeenCalledTimes(2)
  })

  it('does nothing when the first status is already idle', async () => {
    stubFetch({ 'GET /admin/api/monitor/status': () => json(200, status(false)) })
    const client = createTestQueryClient()
    const invalidate = vi.spyOn(client, 'invalidateQueries')
    renderHook(() => useMonitorCompletion(), { wrapper: wrapperFor(client) })
    await waitFor(() => expect(client.getQueryData(keys.monitorStatus)).toBeDefined())
    expect(invalidate).not.toHaveBeenCalled()
  })
})
