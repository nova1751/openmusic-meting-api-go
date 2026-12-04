import { EllipsisIcon, KeyRoundIcon, PencilIcon, ShieldCheckIcon, ShieldIcon, Trash2Icon, UserIcon } from 'lucide-react'
import { useState } from 'react'
import { StatusBadge } from '@/components/status-badge'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Item, ItemActions, ItemContent, ItemDescription, ItemMedia, ItemTitle } from '@/components/ui/item'
import { TableCell, TableRow } from '@/components/ui/table'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { useConfirm } from '@/hooks/use-confirm'
import { api, segment } from '@/lib/api'
import type { Role, UpdateUserRequest, User } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { ROLE_LABELS } from '@/lib/types'
import { formatTime } from '@/lib/utils'
import { RenameUserDialog } from './rename-user-dialog'
import { ResetPasswordDialog } from './reset-password-dialog'

interface UserItemProps {
  user: User
  layout: 'row' | 'card'
  /** The signed-in user cannot demote, rename-in-place or delete themselves here. */
  isSelf: boolean
  onOpenSecurity?: () => void
}

export function UserItem({ user, layout, isSelf, onOpenSecurity }: UserItemProps) {
  const confirm = useConfirm()
  const [renaming, setRenaming] = useState(false)
  const [resetting, setResetting] = useState(false)
  const path = `/users/${segment(user.username)}`
  const nextRole: Role = user.role === 'admin' ? 'user' : 'admin'

  const update = useApiMutation({
    mutationFn: (body: UpdateUserRequest) => api.patch<User>(path, body),
    invalidate: [keys.users],
    success: result => `已将 ${result.username} 设为${ROLE_LABELS[result.role]}`,
  })
  const remove = useApiMutation({
    mutationFn: () => api.delete(path),
    invalidate: [keys.users],
    success: '后台用户已删除',
  })

  async function confirmRemove() {
    const ok = await confirm({
      title: `删除后台用户「${user.username}」？`,
      description: '该用户将无法再登录管理后台。',
      action: '删除',
    })
    if (ok) remove.mutate()
  }

  const menu = (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={`管理 ${user.username}`}
          disabled={update.isPending || remove.isPending}
        >
          <EllipsisIcon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {isSelf && onOpenSecurity ? (
          <DropdownMenuItem onSelect={onOpenSecurity}>
            <ShieldCheckIcon />
            前往个人与安全
          </DropdownMenuItem>
        ) : (
          <DropdownMenuItem disabled={isSelf} onSelect={() => setRenaming(true)}>
            <PencilIcon />
            修改用户名
          </DropdownMenuItem>
        )}
        <DropdownMenuItem disabled={isSelf} onSelect={() => update.mutate({ role: nextRole })}>
          <ShieldIcon />
          设为{ROLE_LABELS[nextRole]}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setResetting(true)}>
          <KeyRoundIcon />
          重置密码
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive" disabled={isSelf} onSelect={confirmRemove}>
          <Trash2Icon />
          删除用户
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )

  if (layout === 'card') {
    return (
      <Item variant="outline" className="bg-card" size="sm" role="listitem">
        <ItemMedia variant="icon">
          <UserIcon />
        </ItemMedia>
        <ItemContent>
          <ItemTitle className="flex-wrap">
            {user.username}
            <Badge variant={user.role === 'admin' ? 'default' : 'secondary'}>{ROLE_LABELS[user.role]}</Badge>
            {user.twoFactorEnabled && <StatusBadge tone="success">双重验证</StatusBadge>}
            {isSelf && <Badge variant="outline">当前账号</Badge>}
          </ItemTitle>
          <ItemDescription className="line-clamp-none">
            {user.createdBy ? `${user.createdBy} ` : ''}创建于 {formatTime(user.createdAt)} · 最近登录 {formatTime(user.lastLoginAt)}
          </ItemDescription>
        </ItemContent>
        <ItemActions>{menu}</ItemActions>
        {renaming && <RenameUserDialog user={user} onClose={() => setRenaming(false)} />}
        {resetting && <ResetPasswordDialog user={user} onClose={() => setResetting(false)} />}
      </Item>
    )
  }

  return (
    <>
      <TableRow>
        <TableCell>
          <div className="flex items-center gap-2">
            <span className="font-medium">{user.username}</span>
            {isSelf && <Badge variant="outline">当前账号</Badge>}
          </div>
          <div className="text-muted-foreground mt-0.5 text-xs tabular-nums">
            {user.createdBy ? `${user.createdBy} ` : ''}创建于 {formatTime(user.createdAt)}
          </div>
        </TableCell>
        <TableCell>
          <Badge variant={user.role === 'admin' ? 'default' : 'secondary'}>{ROLE_LABELS[user.role]}</Badge>
        </TableCell>
        <TableCell>
          <StatusBadge tone={user.twoFactorEnabled ? 'success' : 'neutral'}>
            {user.twoFactorEnabled ? '已开启' : '未开启'}
          </StatusBadge>
        </TableCell>
        <TableCell className="text-muted-foreground text-xs tabular-nums">{formatTime(user.lastLoginAt)}</TableCell>
        <TableCell className="text-right">{menu}</TableCell>
      </TableRow>
      {renaming && <RenameUserDialog user={user} onClose={() => setRenaming(false)} />}
      {resetting && <ResetPasswordDialog user={user} onClose={() => setResetting(false)} />}
    </>
  )
}
