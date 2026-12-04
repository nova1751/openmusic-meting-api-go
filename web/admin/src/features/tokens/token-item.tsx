import { KeyRoundIcon, PencilIcon } from 'lucide-react'
import { useState } from 'react'
import { IconButton } from '@/components/icon-button'
import { Button } from '@/components/ui/button'
import { Item, ItemActions, ItemContent, ItemDescription, ItemMedia, ItemTitle } from '@/components/ui/item'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { useConfirm } from '@/hooks/use-confirm'
import { api, segment } from '@/lib/api'
import type { Token } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { formatTime } from '@/lib/utils'
import { RenameTokenDialog } from './rename-token-dialog'

export function TokenItem({ token }: { token: Token }) {
  const confirm = useConfirm()
  const [renaming, setRenaming] = useState(false)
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

  return (
    <Item variant="outline" size="sm" role="listitem">
      <ItemMedia variant="icon"><KeyRoundIcon /></ItemMedia>
      <ItemContent>
        <ItemTitle>{token.name}</ItemTitle>
        <ItemDescription className="line-clamp-none">
          {token.createdBy ? `${token.createdBy} ` : ''}创建于 {formatTime(token.createdAt)}
          {' · '}最近使用 {formatTime(token.lastUsedAt)} · 调用 {token.usageCount} 次
        </ItemDescription>
      </ItemContent>
      <ItemActions>
        <IconButton label={`重命名 ${token.name}`} onClick={() => setRenaming(true)}>
          <PencilIcon />
        </IconButton>
        <Button size="sm" variant="outline" onClick={confirmRevoke} disabled={revoke.isPending}>撤销</Button>
      </ItemActions>
      {renaming && <RenameTokenDialog token={token} onClose={() => setRenaming(false)} />}
    </Item>
  )
}
