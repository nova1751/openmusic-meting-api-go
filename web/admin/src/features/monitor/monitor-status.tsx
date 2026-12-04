import { useQuery } from '@tanstack/react-query'
import { StatusBadge } from '@/components/status-badge'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { queries } from '@/lib/queries'
import { formatTime } from '@/lib/utils'

/** Live state of the background account checker. */
export function MonitorStatusLine() {
  const { data, error } = useQuery(queries.monitorStatus())
  if (error) return null
  if (!data) return <Skeleton className="h-5 w-full" />
  return (
    <dl className="text-muted-foreground grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
      <dt>状态</dt>
      <dd>
        {data.checking ? (
          <StatusBadge tone="warning">
            <Spinner />
            检查中
          </StatusBadge>
        ) : (
          <StatusBadge tone="neutral">空闲</StatusBadge>
        )}
      </dd>
      <dt>上次检查</dt>
      <dd className="text-foreground">{formatTime(data.lastCheckAt)}</dd>
      <dt>累计</dt>
      <dd className="text-foreground">
        检查 {data.checkCount} 次 · 出错 {data.errorCount} 次
      </dd>
    </dl>
  )
}
