import { useQuery, useQueryClient } from '@tanstack/react-query'
import { DatabaseBackupIcon } from 'lucide-react'
import { ResourceState } from '@/components/resource-state'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { BackupStatus } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { formatTime } from '@/lib/utils'

export function BackupCard() {
  const queryClient = useQueryClient()
  const { data, error, isPending, refetch } = useQuery(queries.backups())

  const backupNow = useApiMutation({
    mutationFn: () => api.post<BackupStatus>('/backups'),
    success: '数据库快照已创建',
    onSuccess: status => queryClient.setQueryData(keys.backups, status),
  })

  return (
    <Card className="self-start">
      <CardHeader>
        <CardTitle>数据备份</CardTitle>
        <CardDescription>开启自动备份后，服务会在启动、变更与每日零点自动生成一致的 SQLite 快照。</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {data ? (
          <>
            <dl className="text-muted-foreground grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
              <dt>本地快照</dt>
              <dd className="text-foreground font-medium tabular-nums">
                {data.count} / {data.maxKept} 份
              </dd>
              <dt>最近备份</dt>
              <dd className="text-foreground">{formatTime(data.latestAt)}</dd>
              <dt>凭据密钥</dt>
              <dd>
                <StatusBadge tone={data.keyInDir ? 'success' : 'warning'}>
                  {data.keyInDir ? '随快照一并备份' : '外置密钥需单独备份'}
                </StatusBadge>
              </dd>
            </dl>
            <Button variant="outline" onClick={() => backupNow.mutate()} disabled={backupNow.isPending}>
              {backupNow.isPending ? <Spinner /> : <DatabaseBackupIcon />}
              立即备份
            </Button>
          </>
        ) : (
          <ResourceState loading={isPending} error={error} onRetry={() => refetch()} rows={2} />
        )}
      </CardContent>
    </Card>
  )
}
