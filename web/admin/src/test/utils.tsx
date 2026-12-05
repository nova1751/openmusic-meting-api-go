import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { vi } from 'vitest'
import { ConfirmProvider } from '@/components/confirm-dialog'
import { TooltipProvider } from '@/components/ui/tooltip'

export function createTestQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
}

export function wrapperFor(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return (
      <QueryClientProvider client={client}>
        <TooltipProvider>
          <ConfirmProvider>{children}</ConfirmProvider>
        </TooltipProvider>
      </QueryClientProvider>
    )
  }
}

/** A JSON response, or an empty one when body is undefined. */
export function json(status: number, body?: unknown) {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
  })
}

type Route = (init: RequestInit | undefined) => Response | Promise<Response>

/**
 * Stubs fetch with handlers keyed by "METHOD /admin/api/path" (query string
 * ignored). Unknown requests fail the test loudly.
 */
export function stubFetch(routes: Record<string, Route>) {
  const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
    const url = new URL(String(input), 'http://localhost')
    const key = `${init?.method ?? 'GET'} ${url.pathname}`
    const route = routes[key]
    if (!route) throw new Error(`unexpected request ${key}`)
    return route(init)
  })
  vi.stubGlobal('fetch', fetchMock)
  /** Requests made so far as "METHOD /path". */
  const calls = () => fetchMock.mock.calls.map(([input, init]) =>
    `${init?.method ?? 'GET'} ${new URL(String(input), 'http://localhost').pathname}`)
  return { fetchMock, calls }
}
