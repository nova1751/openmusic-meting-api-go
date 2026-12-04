import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { KeyRoundIcon, PlusIcon } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { FormField } from '@/components/form-field'
import { ResourceState } from '@/components/resource-state'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from '@/components/ui/input-group'
import { ItemGroup } from '@/components/ui/item'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { CreateTokenRequest, CreateTokenResponse } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { CreatedToken } from './created-token'
import { tokenNameSchema, type TokenNameValues } from './schemas'
import { TokenItem } from './token-item'

export function TokensPanel() {
  const tokens = useQuery(queries.tokens())
  const [secret, setSecret] = useState('')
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
    <Card>
      <CardHeader>
        <CardTitle>API Token</CardTitle>
        <CardDescription>用于调用受保护的接口。Token 只在创建时显示一次。</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-6">
        <form onSubmit={form.handleSubmit(values => create.mutate(values))} noValidate>
          <FormField control={form.control} name="name" label="新建 Token">
            {field => (
              <InputGroup>
                <InputGroupInput {...field} placeholder="Token 名称，例如：博客播放器" />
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
        {secret && <CreatedToken token={secret} onDismiss={() => setSecret('')} />}
        {tokens.data && tokens.data.length > 0 ? (
          <ItemGroup className="gap-3">
            {tokens.data.map(token => <TokenItem key={token.id} token={token} />)}
          </ItemGroup>
        ) : (
          <ResourceState
            loading={tokens.isPending}
            error={tokens.error}
            onRetry={() => tokens.refetch()}
            empty={{ icon: KeyRoundIcon, title: '暂无 Token', description: '创建 Token 后即可调用受保护的接口。' }}
          />
        )}
      </CardContent>
    </Card>
  )
}
