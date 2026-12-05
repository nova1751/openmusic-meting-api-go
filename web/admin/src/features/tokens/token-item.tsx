import { KeyRoundIcon, PencilIcon } from 'lucide-react'
import { IconButton } from '@/components/icon-button'
import { Button } from '@/components/ui/button'
import { Item, ItemActions, ItemContent, ItemDescription, ItemMedia, ItemTitle } from '@/components/ui/item'
import { Spinner } from '@/components/ui/spinner'
import { TableCell, TableRow } from '@/components/ui/table'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { useConfirm } from '@/hooks/use-confirm'
import { api, segment } from '@/lib/api'
import type { Token } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { formatTime } from '@/lib/utils'

interface TokenItemProps {
  token: Token
  layout: 'row' | 'card'
  onRename: () => void
}

export function TokenItem({ token, layout, onRename }: TokenItemProps) {
  const confirm = useConfirm()
  const revoke = useApiMutation({
    mutationFn: () => api.delete(`/tokens/${segment(token.id)}`),
    invalidate: [keys.tokens],
    success: 'Token 已撤销',
  })

  async function confirmRevoke() {
    const ok = await confirm({
      title: `撤销 Token「${token.name}」？`,
      description: '使用此 Token 的客户端将立即失去访问权限。',
      action: '撤销',
    })
    if (ok) revoke.mutate()
  }

  const actions = (
    <div className="flex items-center justify-end gap-1.5">
      <IconButton label={`重命名 ${token.name}`} onClick={onRename} disabled={revoke.isPending}>
        <PencilIcon />
      </IconButton>
      <Button size="sm" variant="outline" onClick={confirmRevoke} disabled={revoke.isPending}>
        {revoke.isPending && <Spinner />}
        撤销
      </Button>
    </div>
  )

  if (layout === 'card') {
    return (
      <Item variant="outline" className="bg-card" size="sm" role="listitem">
        <ItemMedia variant="icon">
          <KeyRoundIcon />
        </ItemMedia>
        <ItemContent className="min-w-0">
          <ItemTitle className="break-all">{token.name}</ItemTitle>
          <ItemDescription className="line-clamp-none">
            {token.createdBy ? `${token.createdBy} ` : ''}创建于 {formatTime(token.createdAt)}
            {' · '}最近使用 {formatTime(token.lastUsedAt)} · 调用 {token.usageCount} 次
          </ItemDescription>
        </ItemContent>
        <ItemActions>{actions}</ItemActions>
      </Item>
    )
  }

  return (
    <TableRow>
      <TableCell className="font-medium">
        <div className="flex items-center gap-2">
          <KeyRoundIcon className="text-muted-foreground size-4 shrink-0" />
          <span className="max-w-xs truncate" title={token.name}>{token.name}</span>
        </div>
        {token.createdBy && <div className="text-muted-foreground mt-0.5 pl-6 text-xs">创建者：{token.createdBy}</div>}
      </TableCell>
      <TableCell className="text-muted-foreground text-xs tabular-nums">{formatTime(token.createdAt)}</TableCell>
      <TableCell className="text-muted-foreground text-xs tabular-nums">{formatTime(token.lastUsedAt)}</TableCell>
      <TableCell className="text-right font-mono text-xs tabular-nums">{token.usageCount}</TableCell>
      <TableCell className="text-right">{actions}</TableCell>
    </TableRow>
  )
}
