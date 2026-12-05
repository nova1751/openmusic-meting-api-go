import { EllipsisIcon, PencilIcon, RadioIcon, Trash2Icon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useConfirm } from '@/hooks/use-confirm'
import type { Account } from '@/lib/api-types'
import { platformLabel } from '@/lib/types'
import type { useAccountActions } from './use-account-actions'

interface AccountMenuProps {
  account: Account
  actions: ReturnType<typeof useAccountActions>
  onEdit: () => void
}

export function AccountMenu({ account, actions, onEdit }: AccountMenuProps) {
  const confirm = useConfirm()
  // The server only accepts an active, valid account as the roaming source.
  const canPrioritize = account.fmPriority || (account.active && account.valid !== false)

  async function remove() {
    const ok = await confirm({
      title: '删除此音源账号？',
      description: `${platformLabel(account.platform)} · ${account.nickname || '未命名账号'}，删除后无法恢复。`,
      action: '删除',
    })
    if (ok) actions.remove.mutate()
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`更多操作 ${account.nickname || '未命名账号'}`}
          disabled={actions.pending}
        >
          <EllipsisIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={onEdit}>
          <PencilIcon />
          编辑
        </DropdownMenuItem>
        <DropdownMenuItem
          disabled={!canPrioritize}
          onSelect={() => actions.update.mutate({ fmPriority: !account.fmPriority })}
        >
          <RadioIcon />
          {account.fmPriority ? '取消漫游优先' : '设为漫游优先'}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive" onSelect={remove}>
          <Trash2Icon />
          删除账号
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
