import { useQuery } from '@tanstack/react-query'
import { HistoryIcon, RefreshCwIcon } from 'lucide-react'
import { IconButton } from '@/components/icon-button'
import { ResourceState } from '@/components/resource-state'
import { StatusBadge, type StatusTone } from '@/components/status-badge'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Item, ItemContent, ItemDescription, ItemGroup, ItemMedia, ItemTitle } from '@/components/ui/item'
import type { MonitorEvent } from '@/lib/api-types'
import { queries } from '@/lib/queries'
import { platformLabel } from '@/lib/types'
import { formatTime } from '@/lib/utils'

const EVENTS: Record<MonitorEvent['type'], { label: string; tone: StatusTone }> = {
  check_complete: { label: '检查完成', tone: 'neutral' },
  cookie_refreshed: { label: '凭据已刷新', tone: 'success' },
  cookie_invalid: { label: '账号失效', tone: 'danger' },
  vip_lost: { label: '会员失效', tone: 'warning' },
  webhook_sent: { label: 'Webhook', tone: 'neutral' },
}

function detail(entry: MonitorEvent) {
  if (entry.type === 'check_complete') return `检查 ${entry.totalChecked ?? 0} 个账号，失败 ${entry.errors ?? 0} 个`
  if (entry.type === 'webhook_sent') return entry.success ? '通知发送成功' : '通知发送失败'
  return [entry.platform && platformLabel(entry.platform), entry.note].filter(Boolean).join(' · ') || '—'
}

export function MonitorEventsCard() {
  const { data, error, isPending, refetch } = useQuery(queries.monitorEvents())
  return (
    <Card>
      <CardHeader>
        <CardTitle>最近记录</CardTitle>
        <CardAction>
          <IconButton label="刷新记录" onClick={() => refetch()}>
            <RefreshCwIcon />
          </IconButton>
        </CardAction>
      </CardHeader>
      <CardContent>
        {data && data.length > 0 ? (
          <ItemGroup>
            {data.map(entry => {
              const event = EVENTS[entry.type] ?? { label: entry.type, tone: 'neutral' as const }
              return (
                <Item key={entry.id} size="sm" className="px-0" role="listitem">
                  <ItemMedia>
                    <StatusBadge tone={event.tone} className="w-20">{event.label}</StatusBadge>
                  </ItemMedia>
                  <ItemContent>
                    <ItemTitle className="font-normal">{detail(entry)}</ItemTitle>
                    <ItemDescription>{formatTime(entry.at)}</ItemDescription>
                  </ItemContent>
                </Item>
              )
            })}
          </ItemGroup>
        ) : (
          <ResourceState
            loading={isPending}
            error={error}
            onRetry={() => refetch()}
            empty={{ icon: HistoryIcon, title: '暂无记录', description: '启用监测或点击“立即检查”后会在这里显示结果。' }}
          />
        )}
      </CardContent>
    </Card>
  )
}
