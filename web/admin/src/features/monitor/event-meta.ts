import type { StatusTone } from '@/components/status-badge'
import type { MonitorEvent } from '@/lib/api-types'
import { platformLabel } from '@/lib/types'

export const MONITOR_EVENTS: Record<MonitorEvent['type'], { label: string; tone: StatusTone }> = {
  check_complete: { label: '检查完成', tone: 'neutral' },
  cookie_refreshed: { label: '凭据已刷新', tone: 'success' },
  cookie_invalid: { label: '账号失效', tone: 'danger' },
  vip_lost: { label: '会员失效', tone: 'warning' },
  webhook_sent: { label: 'Webhook', tone: 'neutral' },
}

export function monitorEventDetail(entry: MonitorEvent): string {
  if (entry.type === 'check_complete') return `检查 ${entry.totalChecked ?? 0} 个账号，失败 ${entry.errors ?? 0} 个`
  if (entry.type === 'webhook_sent') return entry.success ? '通知发送成功' : '通知发送失败'
  return [entry.platform && platformLabel(entry.platform), entry.note].filter(Boolean).join(' · ') || '—'
}
