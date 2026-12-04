import { QueryClient } from '@tanstack/react-query'
import { ApiError } from '@/lib/api'

/** Client errors (4xx) are final; network and server errors retry once. */
export function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        retry: (failures, error) => failures < 1 && !(error instanceof ApiError && error.status < 500),
      },
    },
  })
}
