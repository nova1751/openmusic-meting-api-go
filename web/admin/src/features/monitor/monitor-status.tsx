import { useQuery } from '@tanstack/react-query'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { queries } from '@/lib/queries'
import { formatTime } from '@/lib/utils'

/** Live state of the background account checker. */
export function MonitorStatusLine() {
  const { data, error, refetch } = useQuery(queries.monitorStatus())
  if (error && !data) {
    return (
      <div role="alert" className="text-muted-foreground flex items-center justify-between gap-2 rounded-md border px-3 py-2 text-xs">
        <span>无法获取监测运行状态</span>
        <Button size="xs" variant="outline" onClick={() => refetch()}>重试</Button>
      </div>
    )
  }
  if (!data) return <Skeleton className="h-16 w-full" />
  return (
    <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
      <div className="bg-muted/40 rounded-md border px-3 py-2">
        <dt className="text-muted-foreground text-xs">运行状态</dt>
        <dd className="mt-1" role="status" aria-live="polite">
          {data.checking ? (
            <StatusBadge tone="warning">
              <Spinner />
              检查中
            </StatusBadge>
          ) : (
            <StatusBadge tone="neutral">空闲</StatusBadge>
          )}
        </dd>
      </div>
      <div className="bg-muted/40 rounded-md border px-3 py-2">
        <dt className="text-muted-foreground text-xs">上次检查</dt>
        <dd className="mt-1 truncate text-sm font-medium tabular-nums">{formatTime(data.lastCheckAt)}</dd>
      </div>
      <div className="bg-muted/40 rounded-md border px-3 py-2">
        <dt className="text-muted-foreground text-xs">累计检查</dt>
        <dd className="mt-1 text-sm font-medium tabular-nums">{data.checkCount} 次</dd>
      </div>
      <div className="bg-muted/40 rounded-md border px-3 py-2">
        <dt className="text-muted-foreground text-xs">出错次数</dt>
        <dd className="mt-1 text-sm font-medium tabular-nums">{data.errorCount} 次</dd>
      </div>
    </dl>
  )
}
