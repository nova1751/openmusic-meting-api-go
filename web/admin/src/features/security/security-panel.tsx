import { useQuery } from '@tanstack/react-query'
import { PageHeader } from '@/components/page-header'
import { StatusBadge } from '@/components/status-badge'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { useSession } from '@/hooks/use-session'
import { queries } from '@/lib/queries'
import { ROLE_LABELS } from '@/lib/types'
import { PasswordCard } from './password-card'
import { TwoFactorCard } from './two-factor-card'
import { UsernameCard } from './username-card'

function SecurityCardSkeleton({ title }: { title: string }) {
  return (
    <Card className="self-start">
      <CardHeader>
        <CardTitle>{title}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-24" />
      </CardContent>
    </Card>
  )
}

export function SecurityPanel() {
  const session = useSession()
  const twoFactor = useQuery(queries.twoFactor())
  const requireCode = twoFactor.data?.enabled === true
  const initials = session?.username.trim().slice(0, 2).toUpperCase() || '?'

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="个人与安全" description="管理当前登录账号的用户名、密码与双重验证。" />

      {session && (
        <Card>
          <CardHeader className="flex flex-row items-center gap-3 space-y-0">
            <Avatar className="size-10 rounded-full">
              <AvatarFallback aria-hidden="true" className="bg-primary/10 text-primary text-sm font-semibold">
                {initials}
              </AvatarFallback>
            </Avatar>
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
                用户名与密码修改均通过同源 CSRF 校验，保存后其他设备的登录会自动失效。
              </CardDescription>
            </div>
          </CardHeader>
        </Card>
      )}
      <div className="grid gap-6 lg:grid-cols-2">
        {twoFactor.isPending ? (
          <>
            <SecurityCardSkeleton title="修改用户名" />
            <SecurityCardSkeleton title="修改管理密码" />
          </>
        ) : (
          <>
            <UsernameCard requireCode={requireCode} />
            <PasswordCard requireCode={requireCode} />
          </>
        )}
        <div className="lg:col-span-2">
          <TwoFactorCard />
        </div>
      </div>
    </div>
  )
}
