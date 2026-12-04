import { Skeleton } from '@/components/ui/skeleton'

/** Placeholder while a lazily loaded panel downloads. */
export function PanelSkeleton() {
  return (
    <div className="flex flex-col gap-4 rounded-xl border p-6" aria-busy="true" aria-label="加载中">
      <Skeleton className="h-5 w-32" />
      <Skeleton className="h-4 w-64 max-w-full" />
      <Skeleton className="h-16 w-full" />
      <Skeleton className="h-16 w-full" />
    </div>
  )
}
