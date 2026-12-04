import { MusicIcon, RotateCwIcon, ShieldAlertIcon, ShieldCheckIcon } from 'lucide-react'
import { useId, useState } from 'react'
import { StatusBadge } from '@/components/status-badge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Item, ItemActions, ItemContent, ItemDescription, ItemMedia, ItemTitle } from '@/components/ui/item'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { TableCell, TableRow } from '@/components/ui/table'
import type { Account } from '@/lib/api-types'
import { MEMBERSHIP_LABELS, platformLabel } from '@/lib/types'
import { cn, formatTime } from '@/lib/utils'
import { AccountStatusBadges, AccountTitleBadges } from './account-badges'
import { AccountMenu } from './account-menu'
import { EditAccountDialog } from './edit-account-dialog'
import { useAccountActions } from './use-account-actions'

/** The panel-wide action that opens the QQ verification window. */
export interface OpenQQAction {
  /** Any account's window is being opened. */
  pending: boolean
  /** This account's window is being opened. */
  opening: boolean
  open: () => void
}

interface AccountItemProps {
  account: Account
  layout: 'row' | 'card'
  hasChallenge: boolean
  openQQ: OpenQQAction
}

export function AccountItem({ account, layout, hasChallenge, openQQ }: AccountItemProps) {
  const id = useId()
  const actions = useAccountActions(account)
  const [editing, setEditing] = useState(false)
  const name = account.nickname || '未命名账号'

  const qqButton = hasChallenge && (
    <Button size="sm" onClick={openQQ.open} disabled={actions.pending || openQQ.pending}>
      {openQQ.opening ? <Spinner /> : <ShieldAlertIcon />}
      打开 QQ 验证
    </Button>
  )
  const verifyButton = (
    <Button size="sm" variant="outline" onClick={() => actions.verify.mutate()} disabled={actions.pending}>
      {actions.verify.isPending ? <Spinner /> : <ShieldCheckIcon />}
      验证
    </Button>
  )
  const refreshButton = account.platform === 'tencent' && (
    <Button size="sm" variant="outline" onClick={() => actions.refresh.mutate()} disabled={actions.pending}>
      {actions.refresh.isPending ? <Spinner /> : <RotateCwIcon />}
      续期
    </Button>
  )

  if (layout === 'card') {
    return (
      <Item variant="outline" className="bg-card" role="listitem" data-inactive={!account.active || undefined}>
        <ItemMedia variant="icon">
          <MusicIcon />
        </ItemMedia>
        <ItemContent className="min-w-48 in-data-inactive:opacity-60">
          <ItemTitle className="flex-wrap">
            {name}
            <AccountTitleBadges account={account} />
          </ItemTitle>
          <ItemDescription className="flex flex-wrap items-center gap-2">
            <AccountStatusBadges account={account} />
            {account.valid === false && account.validationError && <span>{account.validationError}</span>}
            {account.validatedAt && <span>上次验证 {formatTime(account.validatedAt)}</span>}
            {account.note && <span className="truncate">{account.note}</span>}
          </ItemDescription>
        </ItemContent>
        <ItemActions className="flex-wrap">
          {qqButton}
          {verifyButton}
          {refreshButton}
          <div className="flex items-center gap-2 pl-1">
            <Switch
              id={id}
              checked={account.active}
              onCheckedChange={active => actions.update.mutate({ active })}
              disabled={actions.pending}
            />
            <Label htmlFor={id} className="font-normal">启用</Label>
            <AccountMenu account={account} actions={actions} onEdit={() => setEditing(true)} />
          </div>
        </ItemActions>
        {editing && <EditAccountDialog account={account} onClose={() => setEditing(false)} />}
      </Item>
    )
  }

  return (
    <>
      <TableRow className={cn(!account.active && 'opacity-65')}>
        <TableCell>
          <div className="flex items-center gap-2">
            <Badge variant="outline">{platformLabel(account.platform)}</Badge>
            <span className="font-medium">{name}</span>
          </div>
          {(account.note || (account.valid === false && account.validationError)) && (
            <div className="text-muted-foreground mt-1 flex flex-wrap gap-x-2 text-xs">
              {account.valid === false && account.validationError && (
                <span className="text-destructive">{account.validationError}</span>
              )}
              {account.note && <span className="max-w-xs truncate">{account.note}</span>}
            </div>
          )}
        </TableCell>
        <TableCell>
          <div className="flex flex-wrap items-center gap-1.5">
            <StatusBadge tone={account.membership === 'free' ? 'neutral' : 'warning'}>
              {MEMBERSHIP_LABELS[account.membership]}
            </StatusBadge>
            {account.fmPriority && <Badge>漫游优先</Badge>}
            {account.source === 'contribution' && (
              <Badge variant="secondary">共享 · {account.contributor || '匿名用户'}</Badge>
            )}
          </div>
        </TableCell>
        <TableCell>
          <div className="flex flex-wrap items-center gap-1.5">
            <AccountStatusBadges account={account} />
          </div>
          {account.validatedAt && (
            <div className="text-muted-foreground mt-1 text-xs tabular-nums">
              上次验证 {formatTime(account.validatedAt)}
            </div>
          )}
        </TableCell>
        <TableCell>
          <div className="flex items-center gap-2">
            <Switch
              id={id}
              aria-label={`启用 ${name}`}
              checked={account.active}
              onCheckedChange={active => actions.update.mutate({ active })}
              disabled={actions.pending}
            />
          </div>
        </TableCell>
        <TableCell className="text-right">
          <div className="flex items-center justify-end gap-1.5">
            {qqButton}
            {verifyButton}
            {refreshButton}
            <AccountMenu account={account} actions={actions} onEdit={() => setEditing(true)} />
          </div>
        </TableCell>
      </TableRow>
      {editing && <EditAccountDialog account={account} onClose={() => setEditing(false)} />}
    </>
  )
}
