import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ActivityIcon,
  ArrowRightIcon,
  CircleAlertIcon,
  GlobeIcon,
  KeyRoundIcon,
  LayersIcon,
  MusicIcon,
  PlayIcon,
  SettingsIcon,
  ShieldAlertIcon,
  ShieldCheckIcon,
} from 'lucide-react'
import { PageHeader } from '@/components/page-header'
import { ResourceState } from '@/components/resource-state'
import { StatusBadge, type StatusTone } from '@/components/status-badge'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, ApiError } from '@/lib/api'
import type { Account, Platform } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { PLATFORMS } from '@/lib/types'
import { formatTime } from '@/lib/utils'
import { MONITOR_EVENTS, monitorEventDetail } from '@/features/monitor/event-meta'

export type NavSection = 'overview' | 'accounts' | 'tokens' | 'site-gateway' | 'monitor' | 'users' | 'settings' | 'security'

interface OverviewPanelProps {
  onNavigate: (section: NavSection) => void
}

function platformSummary(accounts: Account[], platform: Platform): { label: string; tone: StatusTone } {
  const active = accounts.filter(a => a.platform === platform && a.active)
  if (active.length === 0) return { label: '未配置', tone: 'neutral' }
  const valid = active.filter(a => a.valid !== false).length
  if (valid === active.length) return { label: `${valid} 可用`, tone: 'success' }
  if (valid > 0) return { label: `${valid}/${active.length} 可用`, tone: 'warning' }
  return { label: '已失效', tone: 'danger' }
}

export function OverviewPanel({ onNavigate }: OverviewPanelProps) {
  const queryClient = useQueryClient()
  const accounts = useQuery(queries.accounts())
  const challenges = useQuery(queries.challenges())
  const monitor = useQuery(queries.monitor())
  const monitorStatus = useQuery(queries.monitorStatus())
  const events = useQuery(queries.monitorEvents())
  const tokens = useQuery(queries.tokens())
  const users = useQuery(queries.users())
  const twoFactor = useQuery(queries.twoFactor())
  const siteGateway = useQuery(queries.siteGateway())

  const checkNow = useApiMutation({
    mutationFn: () => api.post('/monitor/check'),
    invalidate: [keys.monitorStatus],
    success: '已开始检查账号',
    onError: error => {
      if (error instanceof ApiError && error.status === 409) {
        void queryClient.invalidateQueries({ queryKey: keys.monitorStatus })
      }
    },
  })

  const accountList = accounts.data ?? []
  const activeAccounts = accountList.filter(a => a.active)
  const validCount = activeAccounts.filter(a => a.valid !== false).length
  const invalidCount = activeAccounts.filter(a => a.valid === false).length
  const vipCount = activeAccounts.filter(a => a.valid !== false && a.membership !== 'free').length
  const pendingChallenges = challenges.data?.length ?? 0
  const recentEvents = (events.data ?? []).slice(0, 5)
  const checking = checkNow.isPending || monitorStatus.data?.checking === true

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title="仪表盘"
        description="运行状态、平台覆盖与最近监测事件"
        actions={
          <Button size="sm" onClick={() => checkNow.mutate()} disabled={checking}>
            {checking ? <Spinner /> : <PlayIcon />}
            立即检查账号
          </Button>
        }
      />

      {(pendingChallenges > 0 || invalidCount > 0 || twoFactor.data?.enabled === false) && (
        <div className="flex flex-col gap-3">
          {pendingChallenges > 0 && (
            <Alert>
              <ShieldAlertIcon />
              <AlertTitle className="line-clamp-none">有 {pendingChallenges} 个 QQ 音乐账号等待交互验证</AlertTitle>
              <AlertDescription className="flex w-full flex-wrap items-center justify-between gap-2">
                <span>请前往音源账号页面在本机 Chrome 完成验证或重新扫码登录。</span>
                <Button size="sm" variant="outline" onClick={() => onNavigate('accounts')}>
                  前往处理
                </Button>
              </AlertDescription>
            </Alert>
          )}
          {invalidCount > 0 && (
            <Alert variant="destructive">
              <CircleAlertIcon />
              <AlertTitle className="line-clamp-none">有 {invalidCount} 个已启用音源账号已失效</AlertTitle>
              <AlertDescription className="flex w-full flex-wrap items-center justify-between gap-2">
                <span>建议及时重新扫码登录、更新 Cookie 或尝试 QQ 续期，避免影响取链。</span>
                <Button size="sm" variant="outline" onClick={() => onNavigate('accounts')}>
                  查看账号
                </Button>
              </AlertDescription>
            </Alert>
          )}
          {twoFactor.data?.enabled === false && (
            <Alert>
              <ShieldCheckIcon />
              <AlertTitle className="line-clamp-none">建议开启双重验证（2FA）</AlertTitle>
              <AlertDescription className="flex w-full flex-wrap items-center justify-between gap-2">
                <span>开启后登录和修改用户名/密码都将额外校验动态验证码，进一步提升后台安全性。</span>
                <Button size="sm" variant="outline" onClick={() => onNavigate('security')}>
                  立即开启
                </Button>
              </AlertDescription>
            </Alert>
          )}
        </div>
      )}

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Card className="gap-3 py-4">
          <CardHeader className="px-4">
            <CardDescription>音源账号</CardDescription>
            <CardAction>
              <MusicIcon className="text-muted-foreground size-4" />
            </CardAction>
            <CardTitle className="text-2xl tabular-nums">
              {accounts.isPending ? <Skeleton className="h-7 w-16" /> : `${validCount} / ${accountList.length}`}
            </CardTitle>
          </CardHeader>
          <CardContent className="text-muted-foreground px-4 text-xs">
            {accounts.isPending ? <Skeleton className="h-4 w-28" /> : `已启用 ${activeAccounts.length} · 会员 ${vipCount}`}
          </CardContent>
        </Card>

        <Card className="gap-3 py-4">
          <CardHeader className="px-4">
            <CardDescription>四平台覆盖</CardDescription>
            <CardAction>
              <LayersIcon className="text-muted-foreground size-4" />
            </CardAction>
          </CardHeader>
          <CardContent className="grid grid-cols-2 gap-x-3 gap-y-1.5 px-4 text-xs">
            {PLATFORMS.map(platform => {
              const summary = platformSummary(accountList, platform.value)
              return (
                <div key={platform.value} className="flex items-center justify-between gap-1">
                  <span className="text-muted-foreground truncate">{platform.label.replace('音乐', '')}</span>
                  <StatusBadge tone={summary.tone} className="px-1.5 py-0 text-[11px]">
                    {accounts.isPending ? '—' : summary.label}
                  </StatusBadge>
                </div>
              )
            })}
          </CardContent>
        </Card>

        <Card className="gap-3 py-4">
          <CardHeader className="px-4">
            <CardDescription>自动监测</CardDescription>
            <CardAction>
              <ActivityIcon className="text-muted-foreground size-4" />
            </CardAction>
            <CardTitle className="text-2xl">
              {monitor.isPending ? (
                <Skeleton className="h-7 w-20" />
              ) : monitorStatus.data?.checking ? (
                '检查中'
              ) : monitor.data?.enabled ? (
                '运行中'
              ) : (
                '未开启'
              )}
            </CardTitle>
          </CardHeader>
          <CardContent className="text-muted-foreground px-4 text-xs">
            {monitor.isPending ? (
              <Skeleton className="h-4 w-32" />
            ) : (
              `每 ${monitor.data?.interval ?? 60} 分钟 · 已查 ${monitorStatus.data?.checkCount ?? 0} 次`
            )}
          </CardContent>
        </Card>

        <Card className="gap-3 py-4">
          <CardHeader className="px-4">
            <CardDescription>令牌与权限</CardDescription>
            <CardAction>
              <KeyRoundIcon className="text-muted-foreground size-4" />
            </CardAction>
            <CardTitle className="text-2xl tabular-nums">
              {tokens.isPending ? <Skeleton className="h-7 w-14" /> : `${tokens.data?.length ?? 0} 个 Token`}
            </CardTitle>
          </CardHeader>
          <CardContent className="text-muted-foreground px-4 text-xs">
            {users.isPending ? (
              <Skeleton className="h-4 w-28" />
            ) : (
              `后台用户 ${users.data?.length ?? 0} 人 · 2FA ${twoFactor.data?.enabled ? '已开' : '未开'}`
            )}
          </CardContent>
        </Card>
      </div>

      <div className="grid gap-6 lg:grid-cols-3">
        <Card className="min-w-0 lg:col-span-2">
          <CardHeader>
            <CardTitle>最近监测动态</CardTitle>
            <CardDescription>上次检查：{formatTime(monitorStatus.data?.lastCheckAt)}</CardDescription>
            <CardAction>
              <Button variant="ghost" size="sm" onClick={() => onNavigate('monitor')}>
                查看全部
                <ArrowRightIcon />
              </Button>
            </CardAction>
          </CardHeader>
          <CardContent>
            {recentEvents.length > 0 ? (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-24">事件</TableHead>
                    <TableHead>详情</TableHead>
                    <TableHead className="w-36 text-right">时间</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {recentEvents.map(entry => {
                    const meta = MONITOR_EVENTS[entry.type] ?? { label: entry.type, tone: 'neutral' as const }
                    const detail = monitorEventDetail(entry)
                    return (
                      <TableRow key={entry.id}>
                        <TableCell>
                          <StatusBadge tone={meta.tone}>{meta.label}</StatusBadge>
                        </TableCell>
                        <TableCell className="max-w-xs truncate" title={detail}>{detail}</TableCell>
                        <TableCell className="text-muted-foreground text-right text-xs tabular-nums">
                          {formatTime(entry.at)}
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            ) : (
              <ResourceState
                loading={events.isPending}
                error={events.error}
                onRetry={() => events.refetch()}
                rows={3}
                empty={{
                  icon: ActivityIcon,
                  title: '暂无监测记录',
                  description: '开启定期监测或点击右上角“立即检查账号”后会在此显示结果。',
                }}
              />
            )}
          </CardContent>
        </Card>

        <div className="flex flex-col gap-6 self-start">
          <Card>
            <CardHeader>
              <CardTitle>站点网关</CardTitle>
              <CardDescription>
                {siteGateway.data?.requireSecret ? '边缘密钥模式（Worker）' : '单 VPS 直连模式'}
              </CardDescription>
              <CardAction>
                <StatusBadge tone={siteGateway.data?.listening ? 'success' : 'neutral'}>
                  {siteGateway.isPending ? '—' : siteGateway.data?.listening ? '运行中' : '未启用'}
                </StatusBadge>
              </CardAction>
            </CardHeader>
            <CardContent className="flex flex-col gap-3 text-xs">
              <div className="text-muted-foreground tabular-nums">
                {siteGateway.isPending ? (
                  <Skeleton className="h-4 w-36" />
                ) : siteGateway.data?.config ? (
                  `白名单 ${siteGateway.data.config.collections.length} 个歌单 · ${siteGateway.data.config.origins.length} 个来源${siteGateway.data.config.fm?.enabled ? ' · FM 已开' : ''}`
                ) : (
                  '尚未配置公开白名单'
                )}
              </div>
              <Button variant="outline" size="sm" className="justify-between" onClick={() => onNavigate('site-gateway')}>
                <span className="flex items-center gap-2">
                  <GlobeIcon className="size-4" />
                  管理站点网关与白名单
                </span>
                <ArrowRightIcon />
              </Button>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>快捷操作</CardTitle>
              <CardDescription>常用运维入口</CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-2">
              <Button variant="outline" className="justify-start" onClick={() => onNavigate('accounts')}>
                <MusicIcon />
                管理音源账号与扫码
              </Button>
              <Button variant="outline" className="justify-start" onClick={() => checkNow.mutate()} disabled={checking}>
                {checking ? <Spinner /> : <PlayIcon />}
                立即检查全部账号
              </Button>
              <Button variant="outline" className="justify-start" onClick={() => onNavigate('tokens')}>
                <KeyRoundIcon />
                管理 API Token
              </Button>
              <Button variant="outline" className="justify-start" onClick={() => onNavigate('settings')}>
                <SettingsIcon />
                服务设置与数据备份
              </Button>
              <Button variant="outline" className="justify-start" onClick={() => onNavigate('security')}>
                <ShieldCheckIcon />
                修改用户名、密码与 2FA
              </Button>
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  )
}
