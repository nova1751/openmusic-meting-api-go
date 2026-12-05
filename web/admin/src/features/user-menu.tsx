import { ChevronsUpDownIcon, LogOutIcon, ShieldCheckIcon } from 'lucide-react'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Badge } from '@/components/ui/badge'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { SidebarMenu, SidebarMenuButton, SidebarMenuItem, useSidebar } from '@/components/ui/sidebar'
import type { Session } from '@/lib/api-types'
import { ROLE_LABELS } from '@/lib/types'

interface UserMenuProps {
  session: Session
  onLogout: () => void
  onSecurity?: () => void
}

function initials(username: string) {
  return username.trim().slice(0, 2).toUpperCase() || '?'
}

export function UserMenu({ session, onLogout, onSecurity }: UserMenuProps) {
  const { isMobile } = useSidebar()

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton
              size="lg"
              aria-label={session.username}
              title={session.username}
              className="data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
            >
              <Avatar className="size-8 rounded-lg">
                <AvatarFallback aria-hidden="true" className="bg-primary/10 text-primary rounded-lg text-xs font-semibold">
                  {initials(session.username)}
                </AvatarFallback>
              </Avatar>
              <div className="grid flex-1 text-left text-sm leading-tight">
                <span className="truncate font-medium">{session.username}</span>
                <span className="text-muted-foreground truncate text-xs">{ROLE_LABELS[session.role]}</span>
              </div>
              <ChevronsUpDownIcon className="ml-auto size-4" />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            className="w-(--radix-dropdown-menu-trigger-width) min-w-52 rounded-lg"
            side={isMobile ? 'bottom' : 'right'}
            align="end"
            sideOffset={4}
          >
            <DropdownMenuLabel className="flex items-center justify-between gap-2 font-normal">
              <div className="min-w-0">
                <div className="truncate text-sm font-medium">{session.username}</div>
                <div className="text-muted-foreground text-xs">当前登录会话</div>
              </div>
              <Badge variant="secondary">{ROLE_LABELS[session.role]}</Badge>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            {onSecurity && (
              <DropdownMenuItem onSelect={onSecurity}>
                <ShieldCheckIcon />
                个人与安全
              </DropdownMenuItem>
            )}
            <DropdownMenuItem onSelect={onLogout}>
              <LogOutIcon />
              退出登录
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}
