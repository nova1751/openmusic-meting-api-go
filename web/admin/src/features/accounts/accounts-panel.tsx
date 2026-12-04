import { useQuery, useQueryClient } from '@tanstack/react-query'
import { MusicIcon, RefreshCwIcon } from 'lucide-react'
import { useState } from 'react'
import { IconButton } from '@/components/icon-button'
import { ResourceState } from '@/components/resource-state'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { ItemGroup } from '@/components/ui/item'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, segment } from '@/lib/api'
import { keys, queries } from '@/lib/queries'
import { AccountItem } from './account-item'
import { ManualAccountDialog } from './manual-account-dialog'
import { QQVerificationDialog } from './qq-verification-dialog'
import { QRLoginDialog } from './qr-login-dialog'

export function AccountsPanel() {
  const queryClient = useQueryClient()
  const accounts = useQuery(queries.accounts())
  const challenges = useQuery(queries.challenges())
  const [qqAccount, setQQAccount] = useState('')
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

  return (
    <Card>
      <CardHeader>
        <CardTitle>音源账号</CardTitle>
        <CardDescription>账号凭据保存在服务器上，不会发送到此页面。</CardDescription>
        <CardAction className="flex gap-2">
          <IconButton label="刷新" onClick={refresh}>
            <RefreshCwIcon />
          </IconButton>
          {actions(true)}
        </CardAction>
      </CardHeader>
      <CardContent>
        {accounts.data && accounts.data.length > 0 ? (
          <ItemGroup className="gap-3">
            {accounts.data.map(account => (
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
