import { type QueryClient, queryOptions } from '@tanstack/react-query'
import { api, ApiError } from '@/lib/api'
import type {
  Account,
  BackupStatus,
  Monitor,
  MonitorEvent,
  MonitorStatus,
  OverviewResponse,
  Session,
  Settings,
  SiteGatewayState,
  TencentChallenge,
  Token,
  TwoFactorStatus,
  User,
  Webhook,
} from '@/lib/api-types'

/** Query keys; mutations invalidate by these prefixes. */
export const keys = {
  session: ['session'] as const,
  overview: ['overview'] as const,
  twoFactor: ['profile', '2fa'] as const,
  users: ['users'] as const,
  accounts: ['accounts'] as const,
  challenges: ['accounts', 'challenges'] as const,
  tokens: ['tokens'] as const,
  siteGateway: ['site-gateway'] as const,
  settings: ['settings'] as const,
  backups: ['backups'] as const,
  monitor: ['monitor'] as const,
  monitorStatus: ['monitor', 'status'] as const,
  monitorEvents: ['monitor', 'events'] as const,
  webhook: ['webhook'] as const,
}

export const MONITOR_EVENT_LIMIT = 20

/** Resolves to null when signed out instead of failing. */
async function currentSession({ signal }: { signal?: AbortSignal }) {
  try {
    return await api.get<Session>('/session', { signal })
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return null
    throw error
  }
}

export const queries = {
  session: () => queryOptions({ queryKey: keys.session, queryFn: currentSession, staleTime: Infinity, retry: false }),
  overview: (queryClient: QueryClient) =>
    queryOptions({
      queryKey: keys.overview,
      queryFn: async ({ signal }) => {
        const data = await api.get<OverviewResponse>('/overview', { signal })
        const updatedAt = Date.now()
        queryClient.setQueryData(keys.accounts, data.accounts, { updatedAt })
        queryClient.setQueryData(keys.challenges, data.challenges, { updatedAt })
        queryClient.setQueryData(keys.monitor, data.monitor, { updatedAt })
        queryClient.setQueryData(keys.monitorStatus, data.monitorStatus, { updatedAt })
        queryClient.setQueryData(keys.monitorEvents, data.monitorEvents, { updatedAt })
        queryClient.setQueryData(keys.tokens, data.tokens, { updatedAt })
        queryClient.setQueryData(keys.users, data.users, { updatedAt })
        queryClient.setQueryData(keys.twoFactor, data.twoFactor, { updatedAt })
        queryClient.setQueryData(keys.siteGateway, data.siteGateway, { updatedAt })
        return data
      },
      staleTime: Infinity,
      refetchOnWindowFocus: false,
      refetchOnReconnect: false,
    }),
  twoFactor: () => queryOptions({ queryKey: keys.twoFactor, queryFn: ({ signal }) => api.get<TwoFactorStatus>('/profile/2fa', { signal }) }),
  users: () => queryOptions({ queryKey: keys.users, queryFn: ({ signal }) => api.get<User[]>('/users', { signal }) }),
  accounts: () => queryOptions({ queryKey: keys.accounts, queryFn: ({ signal }) => api.get<Account[]>('/accounts', { signal }) }),
  challenges: () => queryOptions({
    queryKey: keys.challenges,
    queryFn: ({ signal }) => api.get<TencentChallenge[]>('/accounts/challenges', { signal }),
  }),
  tokens: () => queryOptions({ queryKey: keys.tokens, queryFn: ({ signal }) => api.get<Token[]>('/tokens', { signal }) }),
  siteGateway: () => queryOptions({ queryKey: keys.siteGateway, queryFn: ({ signal }) => api.get<SiteGatewayState>('/site-gateway', { signal }) }),
  settings: () => queryOptions({ queryKey: keys.settings, queryFn: ({ signal }) => api.get<Settings>('/settings', { signal }) }),
  backups: () => queryOptions({ queryKey: keys.backups, queryFn: ({ signal }) => api.get<BackupStatus>('/backups', { signal }) }),
  monitor: () => queryOptions({ queryKey: keys.monitor, queryFn: ({ signal }) => api.get<Monitor>('/monitor', { signal }) }),
  monitorStatus: () => queryOptions({
    queryKey: keys.monitorStatus,
    queryFn: ({ signal }) => api.get<MonitorStatus>('/monitor/status', { signal }),
    // Poll faster while a check runs so the spinner clears promptly.
    refetchInterval: query => (query.state.data?.checking ? 2000 : 30000),
  }),
  monitorEvents: () => queryOptions({
    queryKey: keys.monitorEvents,
    queryFn: ({ signal }) => api.get<MonitorEvent[]>(`/monitor/events?limit=${MONITOR_EVENT_LIMIT}`, { signal }),
  }),
  webhook: () => queryOptions({ queryKey: keys.webhook, queryFn: ({ signal }) => api.get<Webhook>('/webhook', { signal }) }),
}
