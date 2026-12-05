import { useQuery } from '@tanstack/react-query'
import { HistoryIcon, RefreshCwIcon } from 'lucide-react'
import { useState } from 'react'
import { IconButton } from '@/components/icon-button'
import { ResourceState } from '@/components/resource-state'
import { StatusBadge, type StatusTone } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Item, ItemContent, ItemDescription, ItemGroup, ItemMedia, ItemTitle } from '@/components/ui/item'
import { Spinner } from '@/components/ui/spinner'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { useIsMobile } from '@/hooks/use-mobile'
import { api } from '@/lib/api'
import type { MonitorEvent } from '@/lib/api-types'
import { MONITOR_EVENT_LIMIT, queries } from '@/lib/queries'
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

interface ExtraPagesState {
  baseUpdatedAt: number
  items: MonitorEvent[]
  exhausted: boolean
}

export function MonitorEventsCard() {
  const isMobile = useIsMobile()
  const { data, dataUpdatedAt, error, isPending, refetch } = useQuery(queries.monitorEvents())
  const [extraState, setExtraState] = useState<ExtraPagesState>({
    baseUpdatedAt: 0,
    items: [],
    exhausted: false,
  })

  const loadMore = useApiMutation({
    mutationFn: (offset: number) =>
      api.get<MonitorEvent[]>(`/monitor/events?limit=${MONITOR_EVENT_LIMIT}&offset=${offset}`),
    onSuccess: nextPage => {
      setExtraState(prev => {
        const base = prev.baseUpdatedAt === dataUpdatedAt ? prev.items : []
        return {
          baseUpdatedAt: dataUpdatedAt,
          items: [...base, ...nextPage],
          exhausted: nextPage.length < MONITOR_EVENT_LIMIT,
        }
      })
    },
  })

  const firstPage = data ?? []
  const extraValid = extraState.baseUpdatedAt === dataUpdatedAt
  const extraItems = extraValid ? extraState.items : []
  const exhausted = extraValid ? extraState.exhausted : false

  const seen = new Set<number>()
  const entries: MonitorEvent[] = []
  for (const entry of [...firstPage, ...extraItems]) {
    if (seen.has(entry.id)) continue
    seen.add(entry.id)
    entries.push(entry)
  }

  const canLoadMore = !exhausted && firstPage.length >= MONITOR_EVENT_LIMIT

  return (
    <Card>
      <CardHeader>
        <CardTitle>最近记录</CardTitle>
        {entries.length > 0 && <CardDescription>已加载 {entries.length} 条监测事件</CardDescription>}
        <CardAction>
          <IconButton label="刷新记录" onClick={() => refetch()}>
            <RefreshCwIcon />
          </IconButton>
        </CardAction>
      </CardHeader>
      <CardContent>
        {entries.length > 0 ? (
          <div className="flex flex-col gap-4">
            {isMobile ? (
              <ItemGroup>
                {entries.map(entry => {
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
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-28">事件</TableHead>
                    <TableHead>详情</TableHead>
                    <TableHead className="w-40 text-right">时间</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {entries.map(entry => {
                    const event = EVENTS[entry.type] ?? { label: entry.type, tone: 'neutral' as const }
                    return (
                      <TableRow key={entry.id}>
                        <TableCell>
                          <StatusBadge tone={event.tone}>{event.label}</StatusBadge>
                        </TableCell>
                        <TableCell>{detail(entry)}</TableCell>
                        <TableCell className="text-muted-foreground text-right text-xs tabular-nums">
                          {formatTime(entry.at)}
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            )}
            {canLoadMore && (
              <div className="flex justify-center">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={loadMore.isPending}
                  onClick={() => loadMore.mutate(entries.length)}
                >
                  {loadMore.isPending && <Spinner />}
                  加载更多
                </Button>
              </div>
            )}
          </div>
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
