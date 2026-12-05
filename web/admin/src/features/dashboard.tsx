import { useQuery, useQueryClient } from '@tanstack/react-query'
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
import { useEffect, useState } from 'react'
import { ErrorBoundary } from '@/components/error-boundary'
import { ModeToggle } from '@/components/mode-toggle'
import { PanelSkeleton } from '@/components/panel-skeleton'
import { ResourceState } from '@/components/resource-state'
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
  useSidebar,
} from '@/components/ui/sidebar'
import { AccountsPanel } from '@/features/accounts/accounts-panel'
import { MonitorPanel } from '@/features/monitor/monitor-panel'
import { useMonitorCompletion } from '@/features/monitor/use-monitor-completion'
import { type NavSection, OverviewPanel } from '@/features/overview/overview-panel'
import { SecurityPanel } from '@/features/security/security-panel'
import { SettingsPanel } from '@/features/settings/settings-panel'
import { TokensPanel } from '@/features/tokens/tokens-panel'
import { UserMenu } from '@/features/user-menu'
import { UsersPanel } from '@/features/users/users-panel'
import type { Session } from '@/lib/api-types'
import { queries } from '@/lib/queries'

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

export function Dashboard(props: DashboardProps) {
  return (
    <SidebarProvider defaultOpen={readSidebarDefaultOpen()}>
      <DashboardShell {...props} />
    </SidebarProvider>
  )
}

function DashboardShell({ session, onLogout }: DashboardProps) {
  const isAdmin = session.role === 'admin'
  const queryClient = useQueryClient()
  const { setOpenMobile } = useSidebar()
  const [section, setSection] = useState<NavSection>(() => hashSection(isAdmin))

  const overview = useQuery({ ...queries.overview(queryClient), enabled: isAdmin })
  const ready = isAdmin && overview.isSuccess
  const accounts = useQuery({ ...queries.accounts(), enabled: ready })
  const challenges = useQuery({ ...queries.challenges(), enabled: ready })
  const monitorStatus = useQuery({ ...queries.monitorStatus(), enabled: ready })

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
    setOpenMobile(false)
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
    <>
      {ready && <MonitorCompletionWatcher />}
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
            <SidebarGroup key={group.title} className="group-data-[collapsible=icon]:py-1">
              <SidebarGroupLabel className="group-data-[collapsible=icon]:pointer-events-none group-data-[collapsible=icon]:select-none">
                {group.title}
              </SidebarGroupLabel>
              <SidebarGroupContent>
                <SidebarMenu>
                  {group.items.map(({ value, label, icon: Icon }) => {
                    const active = activeSection === value
                    return (
                      <SidebarMenuItem key={value}>
                        <SidebarMenuButton
                          isActive={active}
                          tooltip={label}
                          aria-current={active ? 'page' : undefined}
                          onClick={() => navigate(value)}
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
        <SidebarRail aria-label="展开或收起侧边栏" title="展开或收起侧边栏" />
      </Sidebar>

      <SidebarInset className="min-w-0">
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

        <div className="flex flex-1 flex-col gap-6 p-4 md:p-6">
          <ErrorBoundary resetKey={activeSection}>
            {isAdmin && overview.isPending ? (
              <PanelSkeleton />
            ) : isAdmin && overview.isError && !overview.data ? (
              <div className="bg-card rounded-lg border p-6">
                <ResourceState loading={false} error={overview.error} onRetry={() => overview.refetch()} />
              </div>
            ) : (
              renderSection()
            )}
          </ErrorBoundary>
        </div>
      </SidebarInset>
    </>
  )
}
