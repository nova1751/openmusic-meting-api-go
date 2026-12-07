import { useQuery } from '@tanstack/react-query'
import { CircleAlertIcon, ShieldCheckIcon } from 'lucide-react'
import { PageHeader } from '@/components/page-header'
import { ResourceState } from '@/components/resource-state'
import { StatusBadge, type StatusTone } from '@/components/status-badge'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Card, CardContent } from '@/components/ui/card'
import type { SiteGatewayState } from '@/lib/api-types'
import { queries } from '@/lib/queries'
import { SiteGatewayForm } from './site-gateway-form'

function sourceLabel(state: SiteGatewayState): { label: string; tone: StatusTone } {
  switch (state.source) {
    case 'database':
      return { label: '后台管理（热生效）', tone: 'success' }
    case 'file':
      return { label: '配置文件（保存后接管）', tone: 'neutral' }
    default:
      return { label: '尚未配置', tone: 'neutral' }
  }
}

export function SiteGatewayPanel() {
  const { data, error, isPending, refetch } = useQuery(queries.siteGateway())

  if (!data) {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title="站点网关" description="可视化管理公开博客的歌单白名单、音质限制、来源域名与每 IP 限流。" />
        <div className="bg-card rounded-lg border p-6">
          <ResourceState loading={isPending} error={error} onRetry={() => refetch()} rows={5} />
        </div>
      </div>
    )
  }

  const source = sourceLabel(data)

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title="站点网关"
        description="可视化管理公开博客的歌单白名单、音质限制、来源域名与每 IP 限流，保存后免重启热生效。"
      />

      <Card className="min-w-0">
        <CardContent className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <div className="flex flex-col gap-1.5">
            <span className="text-muted-foreground text-xs">监听状态</span>
            <div className="flex items-center gap-2">
              <StatusBadge tone={data.listening ? 'success' : 'warning'}>
                {data.listening ? '运行中' : '未启用监听'}
              </StatusBadge>
              {data.listenAddr && <span className="text-muted-foreground font-mono text-xs">{data.listenAddr}</span>}
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <span className="text-muted-foreground text-xs">接入安全模式</span>
            <div className="flex items-center gap-1.5 text-sm font-medium">
              <ShieldCheckIcon className="text-muted-foreground size-4 shrink-0" />
              <span>{data.requireSecret ? '边缘密钥模式（Worker）' : '单 VPS 直连模式'}</span>
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <span className="text-muted-foreground text-xs">当前配置来源</span>
            <div>
              <StatusBadge tone={source.tone}>{source.label}</StatusBadge>
            </div>
          </div>

          <div className="flex flex-col gap-1.5">
            <span className="text-muted-foreground text-xs">白名单规模</span>
            <span className="text-sm font-medium tabular-nums">
              {data.config
                ? `${data.config.collections.length} 个歌单 · ${data.config.origins.length} 个来源${data.config.fm?.enabled ? ` · FM 已开` : ''}`
                : '未配置'}
            </span>
          </div>
        </CardContent>
      </Card>

      {!data.listening && (
        <Alert>
          <CircleAlertIcon />
          <AlertTitle>站点网关监听尚未开启</AlertTitle>
          <AlertDescription>
            你现在就可以先填写并保存配置；之后重启服务（或显式设置环境变量 <code className="font-mono">METING_SITE_GATEWAY_ADDR=127.0.0.1:3358</code>）时，服务会自动读取数据库配置并开启监听。
          </AlertDescription>
        </Alert>
      )}

      <SiteGatewayForm state={data} />
    </div>
  )
}
