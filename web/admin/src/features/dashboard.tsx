import { useQuery } from '@tanstack/react-query'
import {
  ActivityIcon,
  KeyRoundIcon,
  LayoutDashboardIcon,
  MusicIcon,
  SettingsIcon,
  ShieldCheckIcon,
  UsersIcon,
  type LucideIcon,
} from 'lucide-react'
import { lazy, Suspense, useEffect, useState } from 'react'
import { ErrorBoundary } from '@/components/error-boundary'
import { ModeToggle } from '@/components/mode-toggle'
import { PanelSkeleton } from '@/components/panel-skeleton'
import { Badge } from '@/components/ui/badge'
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from '@/components/ui/breadcrumb'
import { Separator } from '@/components/ui/separator'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarProvider,
  SidebarRail,
  SidebarTrigger,
} from '@/components/ui/sidebar'
import { useMonitorCompletion } from '@/features/monitor/use-monitor-completion'
import type { NavSection } from '@/features/overview/overview-panel'
import { UserMenu } from '@/features/user-menu'
import type { Session } from '@/lib/api-types'
import { queries } from '@/lib/queries'

const loadOverview = () => import('@/features/overview/overview-panel')
const loadAccounts = () => import('@/features/accounts/accounts-panel')
const loadTokens = () => import('@/features/tokens/tokens-panel')
const loadUsers = () => import('@/features/users/users-panel')
const loadMonitor = () => import('@/features/monitor/monitor-panel')
const loadSettings = () => import('@/features/settings/settings-panel')
const loadSecurity = () => import('@/features/security/security-panel')

const OverviewPanel = lazy(() => loadOverview().then(m => ({ default: m.OverviewPanel })))
const AccountsPanel = lazy(() => loadAccounts().then(m => ({ default: m.AccountsPanel })))
const TokensPanel = lazy(() => loadTokens().then(m => ({ default: m.TokensPanel })))
const UsersPanel = lazy(() => loadUsers().then(m => ({ default: m.UsersPanel })))
const MonitorPanel = lazy(() => loadMonitor().then(m => ({ default: m.MonitorPanel })))
const SettingsPanel = lazy(() => loadSettings().then(m => ({ default: m.SettingsPanel })))
const SecurityPanel = lazy(() => loadSecurity().then(m => ({ default: m.SecurityPanel })))

const SECTION_LOADERS: Record<NavSection, () => Promise<unknown>> = {
  overview: loadOverview,
  accounts: loadAccounts,
  tokens: loadTokens,
  monitor: loadMonitor,
  users: loadUsers,
  settings: loadSettings,
  security: loadSecurity,
}

interface NavItem {
  value: NavSection
  label: string
  group: string
  icon: LucideIcon
}

interface NavGroup {
  title: string
  items: NavItem[]
}

const ADMIN_NAV_GROUPS: NavGroup[] = [
  {
    title: '总览',
    items: [{ value: 'overview', label: '仪表盘', group: '总览', icon: LayoutDashboardIcon }],
  },
  {
    title: '核心管理',
    items: [
      { value: 'accounts', label: '音源账号', group: '核心管理', icon: MusicIcon },
      { value: 'tokens', label: 'API Token', group: '核心管理', icon: KeyRoundIcon },
      { value: 'monitor', label: '监测通知', group: '核心管理', icon: ActivityIcon },
    ],
  },
  {
    title: '系统与个人',
    items: [
      { value: 'users', label: '后台用户', group: '系统与个人', icon: UsersIcon },
      { value: 'settings', label: '系统设置', group: '系统与个人', icon: SettingsIcon },
      { value: 'security', label: '个人与安全', group: '系统与个人', icon: ShieldCheckIcon },
    ],
  },
]

const USER_NAV_GROUPS: NavGroup[] = [
  {
    title: '个人',
    items: [{ value: 'security', label: '个人与安全', group: '个人', icon: ShieldCheckIcon }],
  },
]

const ALL_ITEMS = ADMIN_NAV_GROUPS.flatMap(group => group.items)

function hashSection(isAdmin: boolean): NavSection {
  if (!isAdmin) return 'security'
  const hash = window.location.hash.slice(1)
  return ALL_ITEMS.find(item => item.value === hash)?.value ?? 'overview'
}

function readSidebarDefaultOpen(): boolean {
  const match = document.cookie.match(/(?:^|;\s*)sidebar_state=([^;]+)/)
  return match ? match[1] !== 'false' : true
}

/** Refreshes lists after any account check, on every section. */
function MonitorCompletionWatcher() {
  useMonitorCompletion()
  return null
}

interface DashboardProps {
  session: Session
  onLogout: () => void
}

export function Dashboard({ session, onLogout }: DashboardProps) {
  const isAdmin = session.role === 'admin'
  const [section, setSection] = useState<NavSection>(() => hashSection(isAdmin))

  const accounts = useQuery({ ...queries.accounts(), enabled: isAdmin })
  const challenges = useQuery({ ...queries.challenges(), enabled: isAdmin })
  const monitorStatus = useQuery({ ...queries.monitorStatus(), enabled: isAdmin })

  const activeSection: NavSection = isAdmin ? section : 'security'
  const groups = isAdmin ? ADMIN_NAV_GROUPS : USER_NAV_GROUPS
  const currentItem = ALL_ITEMS.find(item => item.value === activeSection) ?? ALL_ITEMS[0]

  const accountCount = accounts.data?.length
  const invalidActiveCount = (accounts.data ?? []).filter(a => a.active && a.valid === false).length
  const attentionCount = (challenges.data?.length ?? 0) + invalidActiveCount
  const checking = monitorStatus.data?.checking === true

  useEffect(() => {
    document.title = `${currentItem.label} · 音乐账号管理`
    return () => {
      document.title = '音乐账号管理'
    }
  }, [currentItem.label])

  useEffect(() => {
    if (!isAdmin) return
    const syncFromHash = () => setSection(hashSection(true))
    window.addEventListener('hashchange', syncFromHash)
    window.addEventListener('popstate', syncFromHash)
    return () => {
      window.removeEventListener('hashchange', syncFromHash)
      window.removeEventListener('popstate', syncFromHash)
    }
  }, [isAdmin])

  function navigate(next: NavSection) {
    if (!isAdmin) return
    setSection(next)
    const targetHash = `#${next}`
    if (window.location.hash !== targetHash) {
      history.pushState(null, '', targetHash)
    }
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

  return (
    <SidebarProvider defaultOpen={readSidebarDefaultOpen()}>
      {isAdmin && <MonitorCompletionWatcher />}
      <Sidebar collapsible="icon" variant="inset">
        <SidebarHeader>
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuButton size="lg" tooltip="音乐账号管理" onClick={() => navigate(isAdmin ? 'overview' : 'security')}>
                <div className="bg-sidebar-primary text-sidebar-primary-foreground flex aspect-square size-8 items-center justify-center rounded-lg">
                  <MusicIcon className="size-4" />
                </div>
                <div className="grid flex-1 text-left text-sm leading-tight">
                  <span className="truncate font-semibold">音乐账号管理</span>
                  <span className="text-muted-foreground truncate text-xs">OpenMusic Meting</span>
                </div>
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarHeader>

        <SidebarContent>
          {groups.map(group => (
            <SidebarGroup key={group.title}>
              <SidebarGroupLabel>{group.title}</SidebarGroupLabel>
              <SidebarGroupContent>
                <SidebarMenu>
                  {group.items.map(({ value, label, icon: Icon }) => {
                    const active = activeSection === value
                    const preload = () => {
                      void SECTION_LOADERS[value]()
                    }
                    return (
                      <SidebarMenuItem key={value}>
                        <SidebarMenuButton
                          isActive={active}
                          tooltip={label}
                          aria-current={active ? 'page' : undefined}
                          onClick={() => navigate(value)}
                          onMouseEnter={preload}
                          onFocus={preload}
                        >
                          <Icon />
                          <span>{label}</span>
                        </SidebarMenuButton>
                        {value === 'accounts' && attentionCount > 0 && (
                          <SidebarMenuBadge>
                            <Badge variant="destructive" className="h-4 min-w-4 px-1 text-[10px] tabular-nums">
                              {attentionCount}
                            </Badge>
                          </SidebarMenuBadge>
                        )}
                        {value === 'accounts' && attentionCount === 0 && accountCount !== undefined && accountCount > 0 && (
                          <SidebarMenuBadge className="text-muted-foreground tabular-nums">{accountCount}</SidebarMenuBadge>
                        )}
                        {value === 'monitor' && checking && (
                          <SidebarMenuBadge>
                            <span aria-label="正在检查" className="bg-warning block size-2 animate-pulse rounded-full" />
                          </SidebarMenuBadge>
                        )}
                      </SidebarMenuItem>
                    )
                  })}
                </SidebarMenu>
              </SidebarGroupContent>
            </SidebarGroup>
          ))}
        </SidebarContent>

        <SidebarFooter>
          <UserMenu session={session} onLogout={onLogout} onSecurity={() => navigate('security')} />
        </SidebarFooter>
        <SidebarRail />
      </Sidebar>

      <SidebarInset>
        <header className="bg-background/95 supports-[backdrop-filter]:bg-background/60 sticky top-0 z-20 flex h-14 shrink-0 items-center gap-2 border-b px-4 backdrop-blur md:rounded-t-xl">
          <SidebarTrigger className="-ml-1" aria-label="切换导航栏" />
          <Separator orientation="vertical" className="mr-2 data-[orientation=vertical]:h-4" />
          <Breadcrumb>
            <BreadcrumbList>
              {isAdmin && activeSection !== 'overview' && (
                <>
                  <BreadcrumbItem className="hidden sm:inline-flex">
                    <BreadcrumbLink asChild>
                      <button type="button" onClick={() => navigate('overview')}>
                        管理后台
                      </button>
                    </BreadcrumbLink>
                  </BreadcrumbItem>
                  <BreadcrumbSeparator className="hidden sm:inline-flex" />
                </>
              )}
              <BreadcrumbItem>
                <BreadcrumbPage>{currentItem.label}</BreadcrumbPage>
              </BreadcrumbItem>
            </BreadcrumbList>
          </Breadcrumb>
          <div className="ml-auto flex items-center gap-2">
            <ModeToggle />
          </div>
        </header>

        <main className="flex flex-1 flex-col gap-6 p-4 md:p-6">
          <ErrorBoundary resetKey={activeSection}>
            <Suspense fallback={<PanelSkeleton />}>{renderSection()}</Suspense>
          </ErrorBoundary>
        </main>
      </SidebarInset>
    </SidebarProvider>
  )
}
