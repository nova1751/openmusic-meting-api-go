import { Skeleton } from '@/components/ui/skeleton'

/** Placeholder while a lazily loaded panel downloads. */
export function PanelSkeleton() {
  return (
    <div className="flex flex-col gap-6" aria-busy="true" aria-label="加载中">
      <div className="space-y-2">
        <Skeleton className="h-7 w-36" />
        <Skeleton className="h-4 w-72 max-w-full" />
      </div>
      <div className="bg-card flex flex-col gap-3 rounded-lg border p-6">
        <Skeleton className="h-10 w-full" />
        <Skeleton className="h-14 w-full" />
        <Skeleton className="h-14 w-full" />
      </div>
    </div>
  )
}
