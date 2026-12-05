import { QueryClient } from '@tanstack/react-query'
import { ApiError, NETWORK_ERROR } from '@/lib/api'

/** Network failures and server errors may be transient; client errors (4xx) are final. */
export function shouldRetry(error: unknown) {
  if (!(error instanceof ApiError)) return true
  return error.status === NETWORK_ERROR || error.status >= 500
}

/** Retries once when shouldRetry allows it. */
export function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        refetchOnWindowFocus: false,
        retry: (failures, error) => failures < 1 && shouldRetry(error),
      },
    },
  })
}
