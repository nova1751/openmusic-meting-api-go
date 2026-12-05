import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { KeyRoundIcon, PlusIcon } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { FormField } from '@/components/form-field'
import { GuideCollapsible } from '@/components/guide-collapsible'
import { PageHeader } from '@/components/page-header'
import { ResourceState } from '@/components/resource-state'
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from '@/components/ui/input-group'
import { ItemGroup } from '@/components/ui/item'
import { Spinner } from '@/components/ui/spinner'
import { Table, TableBody, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { useIsMobile } from '@/hooks/use-mobile'
import { api } from '@/lib/api'
import type { CreateTokenRequest, CreateTokenResponse, Token } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { CreatedToken } from './created-token'
import { RenameTokenDialog } from './rename-token-dialog'
import { tokenNameSchema, type TokenNameValues } from './schemas'
import { TokenItem } from './token-item'

export function TokensPanel() {
  const isMobile = useIsMobile()
  const tokens = useQuery(queries.tokens())
  const [secret, setSecret] = useState('')
  const [renamingToken, setRenamingToken] = useState<Token | null>(null)
  const form = useForm<TokenNameValues>({ resolver: zodResolver(tokenNameSchema), defaultValues: { name: '' } })
  const create = useApiMutation({
    mutationFn: (body: CreateTokenRequest) => api.post<CreateTokenResponse>('/tokens', body),
    invalidate: [keys.tokens],
    onSuccess: result => {
      setSecret(result.secret)
      form.reset()
    },
  })

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="API Token" description="用于服务端或脚本调用受保护的音乐接口。Token 只在创建时显示一次。" />

      <div className="bg-card rounded-lg border p-4 sm:p-5">
        <form onSubmit={form.handleSubmit(values => create.mutate(values))} noValidate>
          <FormField control={form.control} name="name" label="新建 Token">
            {field => (
              <InputGroup>
                <InputGroupInput {...field} placeholder="Token 名称，例如：OpenMusic 主站" />
                <InputGroupAddon align="inline-end">
                  <InputGroupButton type="submit" variant="default" disabled={create.isPending}>
                    {create.isPending ? <Spinner /> : <PlusIcon />}
                    创建
                  </InputGroupButton>
                </InputGroupAddon>
              </InputGroup>
            )}
          </FormField>
        </form>
      </div>

      {secret && <CreatedToken key={secret} token={secret} onDismiss={() => setSecret('')} />}

      {tokens.data && tokens.data.length > 0 ? (
        isMobile ? (
          <ItemGroup className="gap-3">
            {tokens.data.map(token => (
              <TokenItem key={token.id} token={token} layout="card" onRename={() => setRenamingToken(token)} />
            ))}
          </ItemGroup>
        ) : (
          <div className="bg-card overflow-hidden rounded-lg border">
            <Table className="[&_td:first-child]:pl-4 [&_td:last-child]:pr-4 [&_th:first-child]:pl-4 [&_th:last-child]:pr-4">
              <TableHeader>
                <TableRow>
                  <TableHead>名称</TableHead>
                  <TableHead>创建时间</TableHead>
                  <TableHead>最近使用</TableHead>
                  <TableHead className="text-right">调用次数</TableHead>
                  <TableHead className="text-right">操作</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {tokens.data.map(token => (
                  <TokenItem key={token.id} token={token} layout="row" onRename={() => setRenamingToken(token)} />
                ))}
              </TableBody>
            </Table>
          </div>
        )
      ) : (
        <div className="bg-card rounded-lg border p-6">
          <ResourceState
            loading={tokens.isPending}
            error={tokens.error}
            onRetry={() => tokens.refetch()}
            empty={{ icon: KeyRoundIcon, title: '暂无 Token', description: '创建 Token 后即可调用受保护的接口。' }}
          />
        </div>
      )}

      <GuideCollapsible title="接口调用说明">
        <div className="text-muted-foreground space-y-1.5">
          <p>
            调用 <code className="text-foreground">/api</code> 需携带请求头{' '}
            <code className="text-foreground">Authorization: Bearer &lt;token&gt;</code>。
          </p>
          <p>
            开启 OpenMusic 签名时，还需附带 <code className="text-foreground">X-OpenMusic-Assertion</code> 与{' '}
            <code className="text-foreground">X-OpenMusic-Signature</code>。
          </p>
          <p>请勿将 API Token 暴露在浏览器前端代码中，仅在服务端或私有站点网关中使用。</p>
        </div>
      </GuideCollapsible>

      {renamingToken && <RenameTokenDialog token={renamingToken} onClose={() => setRenamingToken(null)} />}
    </div>
  )
}
