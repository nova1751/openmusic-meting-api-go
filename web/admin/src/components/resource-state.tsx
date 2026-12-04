import { CircleAlertIcon, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import { errorMessage } from '@/lib/utils'

interface ResourceStateProps {
  loading: boolean
  /** A query error; shown with a retry button. */
  error?: unknown
  onRetry?: () => void
  /** Placeholder rows shown while loading. */
  rows?: number
  empty?: { icon: LucideIcon; title: string; description?: string; action?: ReactNode }
}

/** Loading skeleton, error, or empty placeholder for a list or card body. */
export function ResourceState({ loading, error, onRetry, rows = 3, empty }: ResourceStateProps) {
  if (loading) {
    return (
      <div className="flex flex-col gap-3" aria-busy="true" aria-label="加载中">
        {Array.from({ length: rows }, (_, index) => <Skeleton key={index} className="h-16 w-full" />)}
      </div>
    )
  }
  if (error) {
    return (
      <Empty className="border">
        <EmptyHeader>
          <EmptyMedia variant="icon"><CircleAlertIcon className="text-destructive" /></EmptyMedia>
          <EmptyTitle>加载失败</EmptyTitle>
          <EmptyDescription>{errorMessage(error)}</EmptyDescription>
        </EmptyHeader>
        {onRetry && <EmptyContent><Button variant="outline" size="sm" onClick={onRetry}>重试</Button></EmptyContent>}
      </Empty>
    )
  }
  if (!empty) return null
  const Icon = empty.icon
  return (
    <Empty className="border border-dashed">
      <EmptyHeader>
        <EmptyMedia variant="icon"><Icon /></EmptyMedia>
        <EmptyTitle>{empty.title}</EmptyTitle>
        {empty.description && <EmptyDescription>{empty.description}</EmptyDescription>}
      </EmptyHeader>
      {empty.action && <EmptyContent>{empty.action}</EmptyContent>}
    </Empty>
  )
}
