import { useQuery } from '@tanstack/react-query'
import { queries } from '@/lib/queries'

/** The signed-in session; the app shell only renders panels once it is known. */
export function useSession() {
  return useQuery(queries.session()).data ?? undefined
}
