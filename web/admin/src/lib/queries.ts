import { queryOptions } from '@tanstack/react-query'
import { api, ApiError } from '@/lib/api'
import type {
  Account,
  BackupStatus,
  Monitor,
  MonitorEvent,
  MonitorStatus,
  Session,
  Settings,
  TencentChallenge,
  Token,
  TwoFactorStatus,
  User,
  Webhook,
} from '@/lib/api-types'

/** Query keys; mutations invalidate by these prefixes. */
export const keys = {
  session: ['session'] as const,
  twoFactor: ['profile', '2fa'] as const,
  users: ['users'] as const,
  accounts: ['accounts'] as const,
  challenges: ['accounts', 'challenges'] as const,
  tokens: ['tokens'] as const,
  settings: ['settings'] as const,
  backups: ['backups'] as const,
  monitor: ['monitor'] as const,
  monitorStatus: ['monitor', 'status'] as const,
  monitorEvents: ['monitor', 'events'] as const,
  webhook: ['webhook'] as const,
}

export const MONITOR_EVENT_LIMIT = 12

/** Resolves to null when signed out instead of failing. */
async function currentSession() {
  try {
    return await api.get<Session>('/session')
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return null
    throw error
  }
}

export const queries = {
  session: () => queryOptions({ queryKey: keys.session, queryFn: currentSession, staleTime: Infinity, retry: false }),
  twoFactor: () => queryOptions({ queryKey: keys.twoFactor, queryFn: () => api.get<TwoFactorStatus>('/profile/2fa') }),
  users: () => queryOptions({ queryKey: keys.users, queryFn: () => api.get<User[]>('/users') }),
  accounts: () => queryOptions({ queryKey: keys.accounts, queryFn: () => api.get<Account[]>('/accounts') }),
  challenges: () => queryOptions({
    queryKey: keys.challenges,
    queryFn: () => api.get<TencentChallenge[]>('/accounts/challenges'),
  }),
  tokens: () => queryOptions({ queryKey: keys.tokens, queryFn: () => api.get<Token[]>('/tokens') }),
  settings: () => queryOptions({ queryKey: keys.settings, queryFn: () => api.get<Settings>('/settings') }),
  backups: () => queryOptions({ queryKey: keys.backups, queryFn: () => api.get<BackupStatus>('/backups') }),
  monitor: () => queryOptions({ queryKey: keys.monitor, queryFn: () => api.get<Monitor>('/monitor') }),
  monitorStatus: () => queryOptions({
    queryKey: keys.monitorStatus,
    queryFn: () => api.get<MonitorStatus>('/monitor/status'),
    // Poll faster while a check runs so the spinner clears promptly.
    refetchInterval: query => (query.state.data?.checking ? 2000 : 30000),
  }),
  monitorEvents: () => queryOptions({
    queryKey: keys.monitorEvents,
    queryFn: () => api.get<MonitorEvent[]>(`/monitor/events?limit=${MONITOR_EVENT_LIMIT}`),
  }),
  webhook: () => queryOptions({ queryKey: keys.webhook, queryFn: () => api.get<Webhook>('/webhook') }),
}
