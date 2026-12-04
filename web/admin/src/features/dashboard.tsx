import { useQuery } from '@tanstack/react-query'
import {
  ActivityIcon,
  KeyRoundIcon,
  LayoutDashboardIcon,
  MenuIcon,
  MusicIcon,
  SettingsIcon,
  ShieldCheckIcon,
  UsersIcon,
  type LucideIcon,
} from 'lucide-react'
import { lazy, Suspense, useState } from 'react'
import { ErrorBoundary } from '@/components/error-boundary'
import { ModeToggle } from '@/components/mode-toggle'
import { PanelSkeleton } from '@/components/panel-skeleton'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { useMonitorCompletion } from '@/features/monitor/use-monitor-completion'
import type { NavSection } from '@/features/overview/overview-panel'
import { UserMenu } from '@/features/user-menu'
import type { Session } from '@/lib/api-types'
import { queries } from '@/lib/queries'
import { ROLE_LABELS } from '@/lib/types'
import { cn } from '@/lib/utils'

const OverviewPanel = lazy(() => import('@/features/overview/overview-panel').then(m => ({ default: m.OverviewPanel })))
const AccountsPanel = lazy(() => import('@/features/accounts/accounts-panel').then(m => ({ default: m.AccountsPanel })))
const TokensPanel = lazy(() => import('@/features/tokens/tokens-panel').then(m => ({ default: m.TokensPanel })))
const UsersPanel = lazy(() => import('@/features/users/users-panel').then(m => ({ default: m.UsersPanel })))
const MonitorPanel = lazy(() => import('@/features/monitor/monitor-panel').then(m => ({ default: m.MonitorPanel })))
const SettingsPanel = lazy(() => import('@/features/settings/settings-panel').then(m => ({ default: m.SettingsPanel })))
const SecurityPanel = lazy(() => import('@/features/security/security-panel').then(m => ({ default: m.SecurityPanel })))

interface NavItem {
  value: NavSection
  label: string
  description: string
  icon: LucideIcon
}

interface NavGroup {
  title: string
  items: NavItem[]
}

const ADMIN_NAV_GROUPS: NavGroup[] = [
  {
    title: '总览',
    items: [{ value: 'overview', label: '仪表盘', description: '运行状态、平台覆盖与最近事件', icon: LayoutDashboardIcon }],
  },
  {
    title: '核心管理',
    items: [
      { value: 'accounts', label: '音源账号', description: '管理四平台 Cookie、扫码登录与会员校验', icon: MusicIcon },
      { value: 'tokens', label: 'API Token', description: '管理受保护接口的访问令牌与调用计数', icon: KeyRoundIcon },
      { value: 'monitor', label: '监测通知', description: '配置定期账号检查与 Webhook 消息推送', icon: ActivityIcon },
    ],
  },
  {
    title: '系统与个人',
    items: [
      { value: 'users', label: '后台用户', description: '管理后台账号、角色权限与密码重置', icon: UsersIcon },
      { value: 'settings', label: '系统设置', description: '配置签名校验、外置服务与数据备份', icon: SettingsIcon },
      { value: 'security', label: '个人与安全', description: '修改用户名、管理密码与双重验证', icon: ShieldCheckIcon },
    ],
  },
]

const USER_NAV_GROUPS: NavGroup[] = [
  {
    title: '个人',
    items: [{ value: 'security', label: '个人与安全', description: '修改用户名、管理密码与双重验证', icon: ShieldCheckIcon }],
  },
]

const ALL_ITEMS = ADMIN_NAV_GROUPS.flatMap(group => group.items)

function initialSection(isAdmin: boolean): NavSection {
  if (!isAdmin) return 'security'
  const hash = window.location.hash.slice(1)
  return ALL_ITEMS.find(item => item.value === hash)?.value ?? 'overview'
}

/** Refreshes lists after any account check, on every section. */
function MonitorCompletionWatcher() {
  useMonitorCompletion()
  return null
}

interface SidebarNavProps {
  groups: NavGroup[]
  current: NavSection
  accountCount?: number
  attentionCount: number
  checking: boolean
  onSelect: (section: NavSection) => void
}

function SidebarNav({ groups, current, accountCount, attentionCount, checking, onSelect }: SidebarNavProps) {
  return (
    <nav aria-label="后台导航" className="flex flex-1 flex-col gap-5 overflow-y-auto px-3 py-4">
      {groups.map(group => (
        <div key={group.title} className="flex flex-col gap-1">
          <div className="text-muted-foreground px-2.5 pb-1 text-xs font-medium">{group.title}</div>
          {group.items.map(({ value, label, icon: Icon }) => {
            const active = current === value
            return (
              <button
                key={value}
                type="button"
                aria-current={active ? 'page' : undefined}
                onClick={() => onSelect(value)}
                className={cn(
                  'flex w-full items-center gap-2.5 rounded-md px-2.5 py-2 text-left text-sm transition-colors',
                  'focus-visible:ring-ring focus-visible:ring-2 focus-visible:outline-none',
                  active
                    ? 'bg-primary text-primary-foreground font-medium shadow-xs'
                    : 'text-muted-foreground hover:bg-muted hover:text-foreground',
                )}
              >
                <Icon className="size-4 shrink-0" />
                <span className="flex-1 truncate">{label}</span>
                {value === 'accounts' && attentionCount > 0 && (
                  <Badge variant={active ? 'secondary' : 'destructive'} className="px-1.5 py-0 text-[11px] tabular-nums">
                    {attentionCount}
                  </Badge>
                )}
                {value === 'accounts' && attentionCount === 0 && accountCount !== undefined && accountCount > 0 && (
                  <span className={cn('text-xs tabular-nums', active ? 'text-primary-foreground/80' : 'text-muted-foreground')}>
                    {accountCount}
                  </span>
                )}
                {value === 'monitor' && checking && (
                  <span
                    aria-label="正在检查"
                    className={cn('size-2 rounded-full', active ? 'bg-primary-foreground' : 'bg-amber-500')}
                  />
                )}
              </button>
            )
          })}
        </div>
      ))}
    </nav>
  )
}

interface DashboardProps {
  session: Session
  onLogout: () => void
}

export function Dashboard({ session, onLogout }: DashboardProps) {
  const isAdmin = session.role === 'admin'
  const [section, setSection] = useState<NavSection>(() => initialSection(isAdmin))
  const [mobileOpen, setMobileOpen] = useState(false)

  const accounts = useQuery({ ...queries.accounts(), enabled: isAdmin })
  const challenges = useQuery({ ...queries.challenges(), enabled: isAdmin })
  const monitorStatus = useQuery({ ...queries.monitorStatus(), enabled: isAdmin })

  const activeSection: NavSection = isAdmin ? section : 'security'
  const groups = isAdmin ? ADMIN_NAV_GROUPS : USER_NAV_GROUPS
  const currentItem = ALL_ITEMS.find(item => item.value === activeSection) ?? ALL_ITEMS[0]

  const invalidActiveCount = (accounts.data ?? []).filter(a => a.active && a.valid === false).length
  const attentionCount = (challenges.data?.length ?? 0) + invalidActiveCount

  function navigate(next: NavSection) {
    setSection(next)
    setMobileOpen(false)
    history.replaceState(null, '', `#${next}`)
  }

  function renderSection() {
    switch (activeSection) {
      case 'overview':
        return <OverviewPanel onNavigate={navigate} />
      case 'accounts':
        return <AccountsPanel />
      case 'tokens':
        return <TokensPanel />
      case 'monitor':
        return <MonitorPanel />
      case 'users':
        return <UsersPanel onOpenSecurity={() => navigate('security')} />
      case 'settings':
        return <SettingsPanel />
      case 'security':
        return <SecurityPanel />
    }
  }

  const brandHeader = (
    <div className="flex h-14 shrink-0 items-center gap-2.5 border-b px-4">
      <div className="bg-primary text-primary-foreground flex size-7 items-center justify-center rounded-md">
        <MusicIcon className="size-4" />
      </div>
      <div className="min-w-0">
        <div className="truncate text-sm font-semibold">音乐账号管理</div>
        <div className="text-muted-foreground truncate text-[11px]">OpenMusic Meting</div>
      </div>
    </div>
  )

  const sidebarFooter = (
    <div className="border-t px-4 py-3">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span className="truncate font-medium">{session.username}</span>
        <Badge variant="outline" className="shrink-0 text-[11px]">
          {ROLE_LABELS[session.role]}
        </Badge>
      </div>
    </div>
  )

  return (
    <div className="bg-muted/40 flex min-h-svh">
      {isAdmin && <MonitorCompletionWatcher />}

      <aside className="bg-background hidden w-60 shrink-0 border-r md:sticky md:top-0 md:flex md:h-svh md:flex-col">
        {brandHeader}
        <SidebarNav
          groups={groups}
          current={activeSection}
          accountCount={accounts.data?.length}
          attentionCount={attentionCount}
          checking={monitorStatus.data?.checking === true}
          onSelect={navigate}
        />
        {sidebarFooter}
      </aside>

      <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
        <SheetContent side="left" className="w-64 gap-0 p-0">
          <SheetHeader className="sr-only">
            <SheetTitle>导航菜单</SheetTitle>
            <SheetDescription>选择管理后台页面</SheetDescription>
          </SheetHeader>
          {brandHeader}
          <SidebarNav
            groups={groups}
            current={activeSection}
            accountCount={accounts.data?.length}
            attentionCount={attentionCount}
            checking={monitorStatus.data?.checking === true}
            onSelect={navigate}
          />
          {sidebarFooter}
        </SheetContent>
      </Sheet>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="bg-background/80 sticky top-0 z-30 border-b backdrop-blur">
          <div className="mx-auto flex h-14 max-w-6xl items-center gap-3 px-4 sm:px-6">
            <Button
              variant="ghost"
              size="icon-sm"
              className="md:hidden"
              aria-label="打开导航菜单"
              onClick={() => setMobileOpen(true)}
            >
              <MenuIcon />
            </Button>
            <div className="flex min-w-0 items-baseline gap-2.5">
              <h1 className="truncate text-base font-semibold">{currentItem.label}</h1>
              <span className="text-muted-foreground hidden truncate text-xs lg:inline">{currentItem.description}</span>
            </div>
            <div className="ml-auto flex items-center gap-1">
              <ModeToggle />
              <UserMenu session={session} onLogout={onLogout} onSecurity={() => navigate('security')} />
            </div>
          </div>
        </header>

        <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-6 sm:px-6">
          <ErrorBoundary resetKey={activeSection}>
            <Suspense fallback={<PanelSkeleton />}>{renderSection()}</Suspense>
          </ErrorBoundary>
        </main>
      </div>
    </div>
  )
}
