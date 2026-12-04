import { QueryClientProvider, useQuery, useQueryClient } from '@tanstack/react-query'
import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmProvider } from '@/components/confirm-dialog'
import { ThemeProvider } from '@/components/theme-provider'
import { Button } from '@/components/ui/button'
import { Spinner } from '@/components/ui/spinner'
import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'
import { api, setCsrfToken, setUnauthorizedHandler } from '@/lib/api'
import type { Session } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { createQueryClient } from '@/lib/query-client'

const LoginPage = lazy(() => import('@/features/auth/login-page').then(module => ({ default: module.LoginPage })))
const Dashboard = lazy(() => import('@/features/dashboard').then(module => ({ default: module.Dashboard })))

export function App() {
  const [queryClient] = useState(createQueryClient)
  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <TooltipProvider>
          <ConfirmProvider>
            <Suspense fallback={<Loading />}>
              <Root />
            </Suspense>
          </ConfirmProvider>
          <Toaster position="bottom-right" />
        </TooltipProvider>
      </ThemeProvider>
    </QueryClientProvider>
  )
}

function Root() {
  const queryClient = useQueryClient()
  const { data: session, error, refetch } = useQuery(queries.session())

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
      toast.error('登录已过期，请重新登录')
    })
    return () => setUnauthorizedHandler(undefined)
  }, [session, signOut])

  const logout = useCallback(async () => {
    try {
      await api.delete('/session')
    } catch {
      // The session is discarded locally either way.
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
