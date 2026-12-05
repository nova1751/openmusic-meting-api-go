import { useMutation, useQueryClient, type QueryKey } from '@tanstack/react-query'
import { toast } from 'sonner'
import { isSessionExpired } from '@/lib/api'
import { errorMessage } from '@/lib/utils'

interface ApiMutationOptions<TData, TVariables> {
  mutationFn: (variables: TVariables) => Promise<TData>
  /** Query keys refetched after success. */
  invalidate?: QueryKey[]
  /** When true, only exact query keys are invalidated rather than matching prefixes. */
  exactInvalidate?: boolean
  /** Success toast; a function may return undefined to stay quiet. */
  success?: string | ((data: TData, variables: TVariables) => string | undefined)
  onSuccess?: (data: TData, variables: TVariables) => void
  /** Runs before the default error toast; return true when the error is fully handled. */
  onError?: (error: Error, variables: TVariables) => boolean | void
}

/**
 * useMutation with the admin conventions: errors become toasts (except an
 * expired session, which the app root reports), successes may toast, and the
 * listed queries are invalidated.
 */
export function useApiMutation<TData = void, TVariables = void>({
  mutationFn,
  invalidate = [],
  exactInvalidate = false,
  success,
  onSuccess,
  onError,
}: ApiMutationOptions<TData, TVariables>) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn,
    onSuccess: async (data, variables) => {
      await Promise.all(
        invalidate.map(queryKey =>
          queryClient.invalidateQueries(exactInvalidate ? { queryKey, exact: true } : { queryKey }),
        ),
      )
      const message = typeof success === 'function' ? success(data, variables) : success
      if (message) toast.success(message)
      onSuccess?.(data, variables)
    },
    onError: (error, variables) => {
      // An expired session has already been reported once by the app root.
      if (isSessionExpired(error) || onError?.(error, variables) === true) return
      toast.error(errorMessage(error))
    },
  })
}
