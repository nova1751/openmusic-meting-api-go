import { useQuery } from '@tanstack/react-query'
import { UsersIcon } from 'lucide-react'
import { useState } from 'react'
import { PageHeader } from '@/components/page-header'
import { ResourceState } from '@/components/resource-state'
import { ItemGroup } from '@/components/ui/item'
import { Table, TableBody, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useIsMobile } from '@/hooks/use-mobile'
import { useSession } from '@/hooks/use-session'
import type { User } from '@/lib/api-types'
import { queries } from '@/lib/queries'
import { CreateUserCard } from './create-user-card'
import { RenameUserDialog } from './rename-user-dialog'
import { ResetPasswordDialog } from './reset-password-dialog'
import { UserItem } from './user-item'

interface UsersPanelProps {
  onOpenSecurity?: () => void
}

export function UsersPanel({ onOpenSecurity }: UsersPanelProps) {
  const isMobile = useIsMobile()
  const users = useQuery(queries.users())
  const session = useSession()
  const [renamingUser, setRenamingUser] = useState<User | null>(null)
  const [resettingUser, setResettingUser] = useState<User | null>(null)

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="后台用户" description="管理员可管理全部设置；普通用户只能修改自己的用户名、密码和双重验证。" />

      <div className="grid gap-6 lg:grid-cols-[1fr_20rem]">
        <div className="min-w-0">
          {users.data && users.data.length > 0 ? (
            isMobile ? (
              <ItemGroup className="gap-3">
                {users.data.map(user => (
                  <UserItem
                    key={user.username}
                    user={user}
                    layout="card"
                    isSelf={user.username === session?.username}
                    onOpenSecurity={onOpenSecurity}
                    onRename={() => setRenamingUser(user)}
                    onResetPassword={() => setResettingUser(user)}
                  />
                ))}
              </ItemGroup>
            ) : (
              <div className="bg-card overflow-hidden rounded-lg border">
                <Table className="[&_td:first-child]:pl-4 [&_td:last-child]:pr-4 [&_th:first-child]:pl-4 [&_th:last-child]:pr-4">
                  <TableHeader>
                    <TableRow>
                      <TableHead>用户名</TableHead>
                      <TableHead>角色</TableHead>
                      <TableHead>双重验证</TableHead>
                      <TableHead>最近登录</TableHead>
                      <TableHead className="w-16 text-right">操作</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {users.data.map(user => (
                      <UserItem
                        key={user.username}
                        user={user}
                        layout="row"
                        isSelf={user.username === session?.username}
                        onOpenSecurity={onOpenSecurity}
                        onRename={() => setRenamingUser(user)}
                        onResetPassword={() => setResettingUser(user)}
                      />
                    ))}
                  </TableBody>
                </Table>
              </div>
            )
          ) : (
            <div className="bg-card rounded-lg border p-6">
              <ResourceState
                loading={users.isPending}
                error={users.error}
                onRetry={() => users.refetch()}
                empty={{ icon: UsersIcon, title: '暂无用户' }}
              />
            </div>
          )}
        </div>

        <CreateUserCard />
      </div>

      {renamingUser && <RenameUserDialog user={renamingUser} onClose={() => setRenamingUser(null)} />}
      {resettingUser && <ResetPasswordDialog user={resettingUser} onClose={() => setResettingUser(null)} />}
    </div>
  )
}
