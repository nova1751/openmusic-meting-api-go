import { useQuery } from '@tanstack/react-query'
import { UserIcon } from 'lucide-react'
import { StatusBadge } from '@/components/status-badge'
import { Badge } from '@/components/ui/badge'
import { Card, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { useSession } from '@/hooks/use-session'
import { queries } from '@/lib/queries'
import { ROLE_LABELS } from '@/lib/types'
import { PasswordCard } from './password-card'
import { TwoFactorCard } from './two-factor-card'
import { UsernameCard } from './username-card'

export function SecurityPanel() {
  const session = useSession()
  const twoFactor = useQuery(queries.twoFactor())
  const requireCode = twoFactor.data?.enabled === true

  return (
    <div className="flex flex-col gap-6">
      {session && (
        <Card>
          <CardHeader className="flex flex-row items-center gap-3 space-y-0">
            <div className="bg-muted flex size-10 shrink-0 items-center justify-center rounded-full">
              <UserIcon className="text-muted-foreground size-5" />
            </div>
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <CardTitle className="truncate">{session.username}</CardTitle>
                <Badge variant={session.role === 'admin' ? 'default' : 'secondary'}>
                  {ROLE_LABELS[session.role]}
                </Badge>
                {twoFactor.data && (
                  <StatusBadge tone={requireCode ? 'success' : 'neutral'}>
                    {requireCode ? '已启用双重验证' : '未启用双重验证'}
                  </StatusBadge>
                )}
              </div>
              <CardDescription className="mt-1">
                可在此修改当前登录账号的用户名、密码与双重验证设置。
              </CardDescription>
            </div>
          </CardHeader>
        </Card>
      )}
      <div className="grid gap-6 lg:grid-cols-2">
        <UsernameCard requireCode={requireCode} />
        <PasswordCard requireCode={requireCode} />
        <div className="lg:col-span-2">
          <TwoFactorCard />
        </div>
      </div>
    </div>
  )
}
