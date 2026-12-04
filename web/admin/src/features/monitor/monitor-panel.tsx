import { PageHeader } from '@/components/page-header'
import { MonitorEventsCard } from './monitor-events-card'
import { MonitorSettingsCard } from './monitor-settings-card'
import { WebhookSettingsCard } from './webhook-settings-card'

export function MonitorPanel() {
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="监测通知" description="配置定期账号检查与 Webhook 异常告警推送。" />
      <div className="grid gap-6 lg:grid-cols-2">
        <div className="grid content-start gap-6">
          <MonitorSettingsCard />
          <MonitorEventsCard />
        </div>
        <WebhookSettingsCard />
      </div>
    </div>
  )
}
