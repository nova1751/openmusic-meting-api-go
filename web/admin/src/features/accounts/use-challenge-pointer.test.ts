import { act, renderHook } from '@testing-library/react'
import type { PointerEvent } from 'react'
import { toast } from 'sonner'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { json, stubFetch } from '@/test/utils'
import { useChallengePointer } from './use-challenge-pointer'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

const BASE = '/accounts/a1/challenge'
let clock = 0

function pointer(type: string, clientX = 50, clientY = 90) {
  clock += 100 // past the move throttle
  vi.setSystemTime(clock)
  return {
    type,
    clientX,
    clientY,
    pointerId: 1,
    currentTarget: {
      setPointerCapture: vi.fn(),
      getBoundingClientRect: () => ({ left: 0, top: 0, width: 200, height: 360 }),
    },
  } as unknown as PointerEvent<HTMLElement>
}

async function flush() {
  await act(async () => {
    for (let i = 0; i < 10; i++) await Promise.resolve()
  })
}

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.mocked(toast.error).mockClear()
})

describe('useChallengePointer', () => {
  it('sends scaled events in order', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    const bodies: unknown[] = []
    stubFetch({ [`POST /admin/api${BASE}/pointer`]: init => (bodies.push(JSON.parse(String(init?.body))), json(204)) })
    const { result } = renderHook(() => useChallengePointer(BASE, true))
    result.current(pointer('pointerdown', 50, 90))
    result.current(pointer('pointermove', 100, 180))
    result.current(pointer('pointerup', 200, 360))
    await flush()
    expect(bodies).toEqual([
      { type: 'down', x: 100, y: 180 },
      { type: 'move', x: 200, y: 360 },
      { type: 'up', x: 400, y: 720 },
    ])
  })

  it('drops the rest of a gesture after a failure and shows one toast', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    const { calls } = stubFetch({ [`POST /admin/api${BASE}/pointer`]: () => json(404, { error: '验证窗口已关闭' }) })
    const { result } = renderHook(() => useChallengePointer(BASE, true))
    result.current(pointer('pointerdown'))
    for (let i = 0; i < 5; i++) result.current(pointer('pointermove'))
    result.current(pointer('pointerup'))
    await flush()
    expect(calls()).toHaveLength(1)
    expect(toast.error).toHaveBeenCalledOnce()
    expect(toast.error).toHaveBeenCalledWith('验证窗口已关闭', { id: 'qq-challenge-pointer' })

    // A new gesture is tried again.
    result.current(pointer('pointerdown'))
    await flush()
    expect(calls()).toHaveLength(2)
  })

  it('still releases a press when a later move fails', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    const types: string[] = []
    stubFetch({
      [`POST /admin/api${BASE}/pointer`]: init => {
        const { type } = JSON.parse(String(init?.body)) as { type: string }
        types.push(type)
        return type === 'move' ? json(500, { error: '截图超时' }) : json(204)
      },
    })
    const { result } = renderHook(() => useChallengePointer(BASE, true))
    result.current(pointer('pointerdown'))
    for (let i = 0; i < 3; i++) result.current(pointer('pointermove'))
    result.current(pointer('pointerup'))
    await flush()
    expect(types).toEqual(['down', 'move', 'up'])
    expect(toast.error).toHaveBeenCalledOnce()
  })

  it('releases a press when unmounted mid-drag', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    const bodies: { type: string }[] = []
    stubFetch({ [`POST /admin/api${BASE}/pointer`]: init => (bodies.push(JSON.parse(String(init?.body))), json(204)) })
    const { result, unmount } = renderHook(() => useChallengePointer(BASE, true))
    result.current(pointer('pointerdown', 50, 90))
    await flush()
    unmount()
    await flush()
    expect(bodies).toEqual([{ type: 'down', x: 100, y: 180 }, { type: 'up', x: 100, y: 180 }])
  })

  it('releases a press when unmounted while pointerdown is still in flight', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    const bodies: { type: string }[] = []
    let resolveDown!: (res: Response) => void
    stubFetch({
      [`POST /admin/api${BASE}/pointer`]: init => {
        const body = JSON.parse(String(init?.body)) as { type: string }
        bodies.push(body)
        if (body.type === 'down') {
          return new Promise<Response>(resolve => {
            resolveDown = resolve
          })
        }
        return json(204)
      },
    })
    const { result, unmount } = renderHook(() => useChallengePointer(BASE, true))
    result.current(pointer('pointerdown', 50, 90))
    await flush()
    expect(bodies).toEqual([{ type: 'down', x: 100, y: 180 }])

    unmount()
    resolveDown(json(204))
    await flush()
    expect(bodies).toEqual([{ type: 'down', x: 100, y: 180 }, { type: 'up', x: 100, y: 180 }])
  })

  it('sends nothing after unmount or while disabled', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    const { calls } = stubFetch({ [`POST /admin/api${BASE}/pointer`]: () => json(204) })
    const disabled = renderHook(() => useChallengePointer(BASE, false))
    disabled.result.current(pointer('pointerdown'))
    const { result, unmount } = renderHook(() => useChallengePointer(BASE, true))
    const send = result.current
    unmount()
    send(pointer('pointerdown'))
    await flush()
    expect(calls()).toEqual([])
  })
})
