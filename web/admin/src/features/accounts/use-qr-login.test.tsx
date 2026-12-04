import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { QRStatus } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { POLL_INTERVAL, useQRLogin } from './use-qr-login'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

function setup(statuses: Array<QRStatus | { status: QRStatus; verifyKey: string }> = []) {
  const queue = [...statuses]
  const { calls } = stubFetch({
    'POST /admin/api/qr': () => json(204),
    'POST /admin/api/qr/poll': () => {
      const next = queue.shift() ?? 'waiting'
      return json(200, typeof next === 'string' ? { status: next } : next)
    },
    'DELETE /admin/api/qr': () => json(204),
  })
  const client = createTestQueryClient()
  const invalidate = vi.spyOn(client, 'invalidateQueries')
  const hook = renderHook(() => useQRLogin(), { wrapper: wrapperFor(client) })
  return { ...hook, calls, invalidate }
}

const tick = () => act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL))
const settle = () => act(() => vi.advanceTimersByTimeAsync(0))

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('useQRLogin', () => {
  it('polls until the login is confirmed, then refreshes accounts', async () => {
    const { result, calls, invalidate } = setup(['waiting', 'scanned', 'confirmed'])
    await act(() => result.current.start('netease'))
    expect(result.current.status).toBe('waiting')
    expect(result.current.image).toContain('/admin/api/qr/image?t=')

    await tick()
    await tick()
    expect(result.current.status).toBe('scanned')
    await tick()
    expect(result.current.status).toBe('confirmed')
    expect(invalidate).toHaveBeenCalledWith({ queryKey: keys.accounts })

    await tick()
    expect(calls().filter(call => call === 'POST /admin/api/qr/poll')).toHaveLength(3)
    // A completed login is not cancelled.
    act(() => result.current.reset())
    await settle()
    expect(calls()).not.toContain('DELETE /admin/api/qr')
  })

  it('cancels an abandoned login on the server', async () => {
    const { result, calls, invalidate } = setup()
    await act(() => result.current.start('tencent'))
    act(() => result.current.reset())
    await settle()
    expect(calls()).toContain('DELETE /admin/api/qr')
    // A confirmation may have landed just before the cancel.
    expect(invalidate).toHaveBeenCalledWith({ queryKey: keys.accounts })
    expect(result.current.status).toBeUndefined()
    await tick()
    expect(calls()).not.toContain('POST /admin/api/qr/poll')
  })

  it('cancels a pending login when unmounted', async () => {
    const { result, calls, unmount } = setup()
    await act(() => result.current.start('kugou'))
    unmount()
    await settle()
    expect(calls()).toContain('DELETE /admin/api/qr')
  })

  it('cancels a code created after the dialog was reset', async () => {
    let created!: () => void
    const { calls } = stubFetch({
      'POST /admin/api/qr': () => new Promise<Response>(resolve => { created = () => resolve(json(204)) }),
      'DELETE /admin/api/qr': () => json(204),
    })
    const { result } = renderHook(() => useQRLogin(), { wrapper: wrapperFor(createTestQueryClient()) })
    let starting!: Promise<void>
    act(() => { starting = result.current.start('netease') })
    act(() => result.current.reset())
    await act(async () => {
      created()
      await starting
    })
    expect(calls()).toContain('DELETE /admin/api/qr')
    expect(result.current.status).toBeUndefined()
  })

  it('ignores a superseded start and does not cancel its replacement', async () => {
    const pending: Array<() => void> = []
    const { calls } = stubFetch({
      'POST /admin/api/qr': () => new Promise<Response>(resolve => pending.push(() => resolve(json(204)))),
      'POST /admin/api/qr/poll': () => json(200, { status: 'waiting' }),
      'DELETE /admin/api/qr': () => json(204),
    })
    const { result } = renderHook(() => useQRLogin(), { wrapper: wrapperFor(createTestQueryClient()) })
    let first!: Promise<void>
    let second!: Promise<void>
    act(() => { first = result.current.start('netease') })
    act(() => { second = result.current.start('tencent') })
    await act(async () => {
      pending[1]()
      await second
      pending[0]()
      await first
    })
    expect(result.current.status).toBe('waiting')
    expect(result.current.starting).toBe(false)
    expect(calls()).not.toContain('DELETE /admin/api/qr')
  })

  it('resumes polling after the Qishui second verification', async () => {
    const { result } = setup([{ status: 'second_verify', verifyKey: 'k1' }, 'confirmed'])
    await act(() => result.current.start('qishui'))
    await tick()
    expect(result.current.verifyKey).toBe('k1')
    await tick()
    expect(result.current.status).toBe('second_verify')

    act(() => result.current.resume())
    expect(result.current.verifyKey).toBe('')
    await tick()
    expect(result.current.status).toBe('confirmed')
  })

  it('keeps its functions stable across renders', async () => {
    const { result, rerender } = setup()
    const { start, resume, reset } = result.current
    rerender()
    expect(result.current.start).toBe(start)
    expect(result.current.resume).toBe(resume)
    expect(result.current.reset).toBe(reset)
  })
})
