import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { keys, queries } from '@/lib/queries'

/**
 * Keeps the monitor status polled and refreshes monitor events and accounts
 * whenever a check finishes, whether it was started from the admin or by the
 * schedule. A check is seen to finish when `checking` turns false, or when an
 * idle status reports a different `checkCount` (which rises as each check
 * starts) than the last idle one: a short check can start and finish between
 * two polls. Mount it once, for administrators.
 */
export function useMonitorCompletion() {
  const queryClient = useQueryClient()
  const status = useQuery(queries.monitorStatus()).data
  const seen = useRef<{ checking: boolean; count: number } | undefined>(undefined)

  useEffect(() => {
    if (!status) return
    const previous = seen.current
    seen.current = { checking: status.checking, count: status.checkCount }
    if (!previous || status.checking) return
    if (!previous.checking && previous.count === status.checkCount) return
    for (const queryKey of [keys.monitorEvents, keys.accounts]) {
      void queryClient.invalidateQueries({ queryKey })
    }
  }, [status, queryClient])
}
