import { ChevronDownIcon, LogOutIcon, ShieldCheckIcon } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import type { Session } from '@/lib/api-types'
import { ROLE_LABELS } from '@/lib/types'

interface UserMenuProps {
  session: Session
  onLogout: () => void
  onSecurity?: () => void
}

export function UserMenu({ session, onLogout, onSecurity }: UserMenuProps) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="sm">
          <span className="max-w-32 truncate">{session.username}</span>
          <ChevronDownIcon className="text-muted-foreground" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-52">
        <DropdownMenuLabel className="flex items-center justify-between gap-2">
          <span className="truncate">{session.username}</span>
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
  )
}
