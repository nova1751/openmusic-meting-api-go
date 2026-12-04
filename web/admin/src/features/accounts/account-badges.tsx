import { StatusBadge } from '@/components/status-badge'
import { Badge } from '@/components/ui/badge'
import type { Account } from '@/lib/api-types'
import { MEMBERSHIP_LABELS, platformLabel } from '@/lib/types'

/** Platform, membership, roaming priority and contributor badges. */
export function AccountTitleBadges({ account }: { account: Account }) {
  return (
    <>
      <Badge variant="outline">{platformLabel(account.platform)}</Badge>
      <StatusBadge tone={account.membership === 'free' ? 'neutral' : 'warning'}>
        {MEMBERSHIP_LABELS[account.membership]}
      </StatusBadge>
      {account.fmPriority && <Badge>漫游优先</Badge>}
      {account.source === 'contribution' && (
        <Badge variant="secondary">共享 · {account.contributor || '匿名用户'}</Badge>
      )}
    </>
  )
}

/** Upstream validity and activation state. */
export function AccountStatusBadges({ account }: { account: Account }) {
  return (
    <>
      {account.valid === null ? (
        <StatusBadge tone="neutral">未验证</StatusBadge>
      ) : (
        <StatusBadge tone={account.valid ? 'success' : 'danger'}>{account.valid ? '有效' : '需重新登录'}</StatusBadge>
      )}
      {!account.active && <StatusBadge tone="neutral">已停用</StatusBadge>}
    </>
  )
}
