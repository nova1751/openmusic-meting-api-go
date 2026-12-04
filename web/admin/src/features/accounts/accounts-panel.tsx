import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MusicIcon, RefreshCwIcon } from 'lucide-react'
import { useState } from 'react'
import { IconButton } from '@/components/icon-button'
import { ResourceState } from '@/components/resource-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { ItemGroup } from '@/components/ui/item'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, segment } from '@/lib/api'
import type { Platform } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { PLATFORMS, platformLabel } from '@/lib/types'
import { AccountItem } from './account-item'
import { ManualAccountDialog } from './manual-account-dialog'
import { QQVerificationDialog } from './qq-verification-dialog'
import { QRLoginDialog } from './qr-login-dialog'

type PlatformFilter = 'all' | Platform

export function AccountsPanel() {
  const queryClient = useQueryClient()
  const accounts = useQuery(queries.accounts())
  const challenges = useQuery(queries.challenges())
  const [qqAccount, setQQAccount] = useState('')
  const [filter, setFilter] = useState<PlatformFilter>('all')
  const pendingChallenges = new Set(challenges.data?.map(challenge => challenge.accountId))

  const openQQ = useApiMutation({
    mutationFn: (id: string) => api.post(`/accounts/${segment(id)}/challenge`),
    onSuccess: (_, id) => setQQAccount(id),
  })

  const refresh = () => queryClient.invalidateQueries({ queryKey: keys.accounts })

  // Compact triggers collapse to icons on narrow screens to keep the header readable.
  const actions = (compact: boolean) => (
    <>
      <ManualAccountDialog compact={compact} />
      <QRLoginDialog compact={compact} />
    </>
  )

  const list = accounts.data ?? []
  const visible = filter === 'all' ? list : list.filter(account => account.platform === filter)
  const activeCount = list.filter(account => account.active).length
  const validCount = list.filter(account => account.active && account.valid !== false).length

  return (
    <Card>
      <CardHeader>
        <CardTitle>音源账号</CardTitle>
        <CardDescription>
          {list.length > 0
            ? `共 ${list.length} 个账号（已启用 ${activeCount} · 可用 ${validCount}），凭据保存在服务器且不会发送到前端。`
            : '账号凭据保存在服务器上，不会发送到此页面。'}
        </CardDescription>
        <CardAction className="flex gap-2">
          <IconButton label="刷新" onClick={refresh}>
            <RefreshCwIcon />
          </IconButton>
          {actions(true)}
        </CardAction>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {list.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="按平台筛选">
            <Button
              size="sm"
              variant={filter === 'all' ? 'default' : 'outline'}
              onClick={() => setFilter('all')}
              className="h-7 gap-1.5 px-2.5 text-xs"
            >
              全部
              <Badge variant={filter === 'all' ? 'secondary' : 'outline'} className="px-1.5 py-0 text-[10px]">
                {list.length}
              </Badge>
            </Button>
            {PLATFORMS.map(platform => {
              const count = list.filter(item => item.platform === platform.value).length
              const active = filter === platform.value
              return (
                <Button
                  key={platform.value}
                  size="sm"
                  variant={active ? 'default' : 'outline'}
                  onClick={() => setFilter(platform.value)}
                  className="h-7 gap-1.5 px-2.5 text-xs"
                >
                  {platform.label}
                  <Badge variant={active ? 'secondary' : 'outline'} className="px-1.5 py-0 text-[10px]">
                    {count}
                  </Badge>
                </Button>
              )
            })}
          </div>
        )}

        {visible.length > 0 ? (
          <ItemGroup className="gap-3">
            {visible.map(account => (
              <AccountItem
                key={account.id}
                account={account}
                hasChallenge={pendingChallenges.has(account.id)}
                // The server runs one verification browser, so every button waits.
                openQQ={{
                  pending: openQQ.isPending,
                  opening: openQQ.isPending && openQQ.variables === account.id,
                  open: () => openQQ.mutate(account.id),
                }}
              />
            ))}
          </ItemGroup>
        ) : list.length > 0 ? (
          <ResourceState
            loading={false}
            empty={{
              icon: MusicIcon,
              title: `暂无${platformLabel(filter)}账号`,
              description: '可以通过上方“手动添加”或“扫码登录”添加该平台账号。',
              action: (
                <Button size="sm" variant="outline" onClick={() => setFilter('all')}>
                  查看全部账号
                </Button>
              ),
            }}
          />
        ) : (
          <ResourceState
            loading={accounts.isPending}
            error={accounts.error}
            onRetry={() => accounts.refetch()}
            empty={{
              icon: MusicIcon,
              title: '暂无音源账号',
              description: '通过扫码登录或粘贴 Cookie 添加第一个账号。',
              action: <div className="flex gap-2">{actions(false)}</div>,
            }}
          />
        )}
      </CardContent>
      {qqAccount && (
        <QQVerificationDialog
          accountId={qqAccount}
          onClose={() => setQQAccount('')}
          onResolved={() => setQQAccount('')}
        />
      )}
    </Card>
  )
}
