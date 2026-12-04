import {
  ActivityIcon,
  KeyRoundIcon,
  MusicIcon,
  SettingsIcon,
  ShieldCheckIcon,
  UsersIcon,
} from 'lucide-react'
import { lazy, Suspense, useState } from 'react'
import { ErrorBoundary } from '@/components/error-boundary'
import { ModeToggle } from '@/components/mode-toggle'
import { PanelSkeleton } from '@/components/panel-skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useMonitorCompletion } from '@/features/monitor/use-monitor-completion'
import { UserMenu } from '@/features/user-menu'
import type { Session } from '@/lib/api-types'

const AccountsPanel = lazy(() => import('@/features/accounts/accounts-panel').then(m => ({ default: m.AccountsPanel })))
const TokensPanel = lazy(() => import('@/features/tokens/tokens-panel').then(m => ({ default: m.TokensPanel })))
const UsersPanel = lazy(() => import('@/features/users/users-panel').then(m => ({ default: m.UsersPanel })))
const MonitorPanel = lazy(() => import('@/features/monitor/monitor-panel').then(m => ({ default: m.MonitorPanel })))
const SettingsPanel = lazy(() => import('@/features/settings/settings-panel').then(m => ({ default: m.SettingsPanel })))
const SecurityPanel = lazy(() => import('@/features/security/security-panel').then(m => ({ default: m.SecurityPanel })))

const TABS = [
  { value: 'accounts', label: '音源账号', icon: MusicIcon, panel: AccountsPanel },
  { value: 'tokens', label: 'API Token', icon: KeyRoundIcon, panel: TokensPanel },
  { value: 'users', label: '后台用户', icon: UsersIcon, panel: UsersPanel },
  { value: 'monitor', label: '监测通知', icon: ActivityIcon, panel: MonitorPanel },
  { value: 'settings', label: '设置', icon: SettingsIcon, panel: SettingsPanel },
  { value: 'security', label: '安全设置', icon: ShieldCheckIcon, panel: SecurityPanel },
] as const

type TabValue = (typeof TABS)[number]['value']

function initialTab(): TabValue {
  const hash = window.location.hash.slice(1)
  return TABS.find(tab => tab.value === hash)?.value ?? 'accounts'
}

/** Refreshes lists after any account check, on every tab. */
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
  const [tab, setTab] = useState(initialTab)

  function changeTab(value: string) {
    setTab(value as TabValue)
    history.replaceState(null, '', `#${value}`)
  }

  return (
    <div className="bg-muted/40 min-h-svh">
      <header className="bg-background/80 sticky top-0 z-40 border-b backdrop-blur">
        <div className="mx-auto flex h-14 max-w-5xl items-center gap-2 px-4">
          <div className="bg-primary text-primary-foreground flex size-7 items-center justify-center rounded-md">
            <MusicIcon className="size-4" />
          </div>
          <h1 className="font-semibold">音乐账号管理</h1>
          <div className="ml-auto flex items-center gap-1">
            <ModeToggle />
            <UserMenu session={session} onLogout={onLogout} />
          </div>
        </div>
      </header>
      <main className="mx-auto max-w-5xl px-4 py-6">
        {isAdmin && <MonitorCompletionWatcher />}
        {isAdmin ? (
          <Tabs value={tab} onValueChange={changeTab} className="gap-6">
            <div className="-mx-4 overflow-x-auto px-4">
              <TabsList>
                {TABS.map(({ value, label, icon: Icon }) => (
                  <TabsTrigger key={value} value={value} className="px-3">
                    <Icon />
                    {label}
                  </TabsTrigger>
                ))}
              </TabsList>
            </div>
            {TABS.map(({ value, panel: Panel }) => (
              <TabsContent key={value} value={value}>
                <ErrorBoundary resetKey={tab}>
                  <Suspense fallback={<PanelSkeleton />}>
                    <Panel />
                  </Suspense>
                </ErrorBoundary>
              </TabsContent>
            ))}
          </Tabs>
        ) : (
          <ErrorBoundary>
            <Suspense fallback={<PanelSkeleton />}>
              <SecurityPanel />
            </Suspense>
          </ErrorBoundary>
        )}
      </main>
    </div>
  )
}
