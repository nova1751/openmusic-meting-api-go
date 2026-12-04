import { useQuery } from '@tanstack/react-query'
import { UsersIcon } from 'lucide-react'
import { ResourceState } from '@/components/resource-state'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { ItemGroup } from '@/components/ui/item'
import { useSession } from '@/hooks/use-session'
import { queries } from '@/lib/queries'
import { CreateUserCard } from './create-user-card'
import { UserItem } from './user-item'

interface UsersPanelProps {
  onOpenSecurity?: () => void
}

export function UsersPanel({ onOpenSecurity }: UsersPanelProps) {
  const users = useQuery(queries.users())
  const session = useSession()

  return (
    <div className="grid gap-6 lg:grid-cols-[1fr_20rem]">
      <Card>
        <CardHeader>
          <CardTitle>后台用户</CardTitle>
          <CardDescription>管理员可管理全部设置；普通用户只能修改自己的用户名、密码和双重验证。</CardDescription>
        </CardHeader>
        <CardContent>
          {users.data && users.data.length > 0 ? (
            <ItemGroup className="gap-3">
              {users.data.map(user => (
                <UserItem
                  key={user.username}
                  user={user}
                  isSelf={user.username === session?.username}
                  onOpenSecurity={onOpenSecurity}
                />
              ))}
            </ItemGroup>
          ) : (
            <ResourceState
              loading={users.isPending}
              error={users.error}
              onRetry={() => users.refetch()}
              empty={{ icon: UsersIcon, title: '暂无用户' }}
            />
          )}
        </CardContent>
      </Card>
      <CreateUserCard />
    </div>
  )
}
