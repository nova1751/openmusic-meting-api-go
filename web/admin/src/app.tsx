import { QueryClientProvider, useQuery, useQueryClient } from '@tanstack/react-query'
import { WifiOffIcon } from 'lucide-react'
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { ErrorBoundary } from '@/components/error-boundary'
import { ThemeProvider } from '@/components/theme-provider'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'
import { api, ApiError, setCsrfToken, setUnauthorizedHandler } from '@/lib/api'
import type { Session } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { createQueryClient } from '@/lib/query-client'
import { LoginPage } from '@/features/auth/login-page'

const SESSION_EXPIRED_TOAST = 'session-expired'

const Dashboard = lazy(() => import('@/features/dashboard').then(module => ({ default: module.Dashboard })))

export function App() {
  const [queryClient] = useState(createQueryClient)
  const online = useOnlineStatus()
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <TooltipProvider>
          <ErrorBoundary fullScreen>
            {!online && (
              <div
                role="status"
                aria-live="polite"
                className="bg-destructive text-destructive-foreground flex items-center justify-center gap-2 px-4 py-1.5 text-xs font-medium"
              >
                <WifiOffIcon className="size-3.5 shrink-0" />
                当前处于离线状态，操作将在恢复网络连接后可用
              </div>
            )}
            <Suspense fallback={<Loading />}>
              <Root />
            </Suspense>
          </ErrorBoundary>
          <Toaster position="bottom-right" />
        </TooltipProvider>
      </ThemeProvider>
    </QueryClientProvider>
  )
}

function useOnlineStatus() {
  const [online, setOnline] = useState(() => (typeof navigator === 'undefined' ? true : navigator.onLine))
  useEffect(() => {
    const onOnline = () => setOnline(true)
    const onOffline = () => setOnline(false)
    window.addEventListener('online', onOnline)
    window.addEventListener('offline', onOffline)
    return () => {
      window.removeEventListener('online', onOnline)
      window.removeEventListener('offline', onOffline)
    }
  }, [])
  return online
}

function Root() {
  const queryClient = useQueryClient()
  const { data: session, error, refetch } = useQuery(queries.session())
  const loggingOut = useRef(false)

  useEffect(() => {
    setCsrfToken(session?.csrf ?? '')
  }, [session])

  const signIn = useCallback((next: Session) => {
    setCsrfToken(next.csrf)
    queryClient.setQueryData(keys.session, next)
  }, [queryClient])

  const signOut = useCallback(() => {
    setCsrfToken('')
    // Drop every cached resource so the next user starts clean.
    queryClient.removeQueries({ predicate: query => query.queryKey[0] !== keys.session[0] })
    queryClient.setQueryData(keys.session, null)
  }, [queryClient])

  useEffect(() => {
    if (!session) return
    setUnauthorizedHandler(() => {
      signOut()
      // Concurrent requests can all fail with 401; the fixed id shows one toast.
      toast.error('登录已过期，请重新登录', { id: SESSION_EXPIRED_TOAST })
    })
    return () => setUnauthorizedHandler(undefined)
  }, [session, signOut])

  const logout = useCallback(async () => {
    if (loggingOut.current) return
    loggingOut.current = true
    // Signing out anyway, so an already expired session is not worth reporting.
    setUnauthorizedHandler(undefined)
    try {
      await api.delete('/session')
    } catch (cause) {
      // The session is discarded locally either way; the server expires it too.
      if (!(cause instanceof ApiError && cause.status === 401)) console.warn('logout request failed', cause)
    } finally {
      loggingOut.current = false
    }
    signOut()
    toast.success('已退出登录')
  }, [signOut])

  if (error) {
    return (
      <div className="text-muted-foreground flex min-h-svh flex-col items-center justify-center gap-3 text-sm">
        <p>无法连接管理服务。</p>
        <Button variant="outline" size="sm" onClick={() => refetch()}>重试</Button>
      </div>
    )
  }
  if (session === undefined) return <Loading />
  if (session === null) return <LoginPage onLogin={signIn} />
  return <Dashboard session={session} onLogout={logout} />
}

function Loading() {
  return (
    <div className="text-muted-foreground flex min-h-svh items-center justify-center gap-2 text-sm">
      <Spinner /> 加载中…
    </div>
  )
}
