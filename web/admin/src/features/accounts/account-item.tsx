import { MusicIcon, RotateCwIcon, ShieldAlertIcon, ShieldCheckIcon } from 'lucide-react'
import { useId, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Item, ItemActions, ItemContent, ItemDescription, ItemMedia, ItemTitle } from '@/components/ui/item'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import type { Account } from '@/lib/api-types'
import { formatTime } from '@/lib/utils'
import { AccountMenu } from './account-menu'
import { AccountStatusBadges, AccountTitleBadges } from './account-badges'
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
  hasChallenge: boolean
  openQQ: OpenQQAction
}

export function AccountItem({ account, hasChallenge, openQQ }: AccountItemProps) {
  const id = useId()
  const actions = useAccountActions(account)
  const [editing, setEditing] = useState(false)
  const name = account.nickname || '未命名账号'

  return (
    <Item variant="outline" role="listitem" data-inactive={!account.active || undefined}>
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
        {hasChallenge && (
          <Button size="sm" onClick={openQQ.open} disabled={actions.pending || openQQ.pending}>
            {openQQ.opening ? <Spinner /> : <ShieldAlertIcon />}
            打开 QQ 验证
          </Button>
        )}
        <Button size="sm" variant="outline" onClick={() => actions.verify.mutate()} disabled={actions.pending}>
          {actions.verify.isPending ? <Spinner /> : <ShieldCheckIcon />}
          验证
        </Button>
        {account.platform === 'tencent' && (
          <Button size="sm" variant="outline" onClick={() => actions.refresh.mutate()} disabled={actions.pending}>
            {actions.refresh.isPending ? <Spinner /> : <RotateCwIcon />}
            续期
          </Button>
        )}
        {/* Kept together so the menu never wraps onto a line of its own. */}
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
