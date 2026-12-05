import { useQuery } from '@tanstack/react-query'
import { ResourceState } from '@/components/resource-state'
import { StatusBadge } from '@/components/status-badge'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { queries } from '@/lib/queries'
import { TwoFactorDisableForm } from './two-factor-disable-form'
import { TwoFactorSetup } from './two-factor-setup'

export function TwoFactorCard() {
  const { data, error, isPending, refetch } = useQuery(queries.twoFactor())
  const enabled = data?.enabled
  return (
    <Card className="self-start">
      <CardHeader>
        <CardTitle>双重验证</CardTitle>
        <CardDescription>登录、修改用户名或密码时额外要求验证器中的动态验证码。</CardDescription>
        {enabled !== undefined && (
          <CardAction>
            <StatusBadge tone={enabled ? 'success' : 'neutral'}>{enabled ? '已启用' : '未启用'}</StatusBadge>
          </CardAction>
        )}
      </CardHeader>
      <CardContent>
        {enabled === undefined ? <ResourceState loading={isPending} error={error} onRetry={() => refetch()} rows={1} />
          : enabled ? <TwoFactorDisableForm /> : <TwoFactorSetup />}
      </CardContent>
    </Card>
  )
}
