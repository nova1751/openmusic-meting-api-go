import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TooltipProvider } from '@/components/ui/tooltip'
import type { MonitorEvent } from '@/lib/api-types'
import { MONITOR_EVENT_LIMIT } from '@/lib/queries'
import { createTestQueryClient, json, stubFetch, wrapperFor } from '@/test/utils'
import { MonitorEventsCard } from './monitor-events-card'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  vi.unstubAllGlobals()
})

const makeEvents = (startId: number, count: number): MonitorEvent[] =>
  Array.from({ length: count }, (_, idx) => ({
    id: startId + idx,
    at: 1700000000000 - (startId + idx) * 60_000,
    type: 'cookie_refreshed',
    platform: 'netease',
    note: `事件记录 #${startId + idx}`,
  }))

describe('MonitorEventsCard', () => {
  it('renders desktop table and paginates older monitor events on demand', async () => {
    const page1 = makeEvents(1, MONITOR_EVENT_LIMIT)
    const page2 = makeEvents(MONITOR_EVENT_LIMIT + 1, 3)

    let requestCount = 0
    const { fetchMock } = stubFetch({
      'GET /admin/api/monitor/events': () => {
        requestCount += 1
        return json(200, requestCount === 1 ? page1 : page2)
      },
    })

    render(
      <TooltipProvider>
        <MonitorEventsCard />
      </TooltipProvider>,
      { wrapper: wrapperFor(createTestQueryClient()) },
    )

    expect(await screen.findByRole('table')).toBeInTheDocument()
    expect(screen.getByText(`已加载 ${MONITOR_EVENT_LIMIT} 条监测事件`)).toBeInTheDocument()
    const loadMore = screen.getByRole('button', { name: '加载更多' })

    const user = userEvent.setup()
    await user.click(loadMore)

    expect(await screen.findByText(`已加载 ${MONITOR_EVENT_LIMIT + 3} 条监测事件`)).toBeInTheDocument()
    expect(screen.getByText(/事件记录 #23/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '加载更多' })).not.toBeInTheDocument()
    expect(fetchMock).toHaveBeenLastCalledWith(
      `/admin/api/monitor/events?limit=${MONITOR_EVENT_LIMIT}&offset=${MONITOR_EVENT_LIMIT}`,
      expect.any(Object),
    )
  })
})
