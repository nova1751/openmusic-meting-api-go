import { useQuery } from '@tanstack/react-query'
import { PageHeader } from '@/components/page-header'
import { ResourceState } from '@/components/resource-state'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { queries } from '@/lib/queries'
import { BackupCard } from './backup-card'
import { SettingsForm } from './settings-form'

export function SettingsPanel() {
  const { data, error, isPending, refetch } = useQuery(queries.settings())
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="系统设置" description="配置签名校验、外置服务与本地加密备份。" />
      <div className="grid gap-6 lg:grid-cols-[1fr_20rem]">
        <Card className="min-w-0">
          <CardHeader>
            <CardTitle>服务参数</CardTitle>
            <CardDescription>保存在服务器数据库中，立即生效。由环境变量固定的项目无法在此修改。</CardDescription>
          </CardHeader>
          <CardContent>
            {data ? (
              <SettingsForm initial={data} />
            ) : (
              <ResourceState loading={isPending} error={error} onRetry={() => refetch()} rows={4} />
            )}
          </CardContent>
        </Card>
        <BackupCard />
      </div>
    </div>
  )
}
