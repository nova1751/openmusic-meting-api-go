import { useMutation, useQueryClient, type QueryKey } from '@tanstack/react-query'
import { toast } from 'sonner'
import { errorMessage } from '@/lib/utils'

interface ApiMutationOptions<TData, TVariables> {
  mutationFn: (variables: TVariables) => Promise<TData>
  /** Query key prefixes refetched after success. */
  invalidate?: QueryKey[]
  /** Success toast; a function may return undefined to stay quiet. */
  success?: string | ((data: TData, variables: TVariables) => string | undefined)
  onSuccess?: (data: TData, variables: TVariables) => void
}

/**
 * useMutation with the admin conventions: errors become toasts, successes may
 * toast, and the listed queries are invalidated.
 */
export function useApiMutation<TData = void, TVariables = void>({
  mutationFn,
  invalidate = [],
  success,
  onSuccess,
}: ApiMutationOptions<TData, TVariables>) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn,
    onSuccess: async (data, variables) => {
      await Promise.all(invalidate.map(queryKey => queryClient.invalidateQueries({ queryKey })))
      const message = typeof success === 'function' ? success(data, variables) : success
      if (message) toast.success(message)
      onSuccess?.(data, variables)
    },
    onError: error => {
      toast.error(errorMessage(error))
    },
  })
}
