import { MonitorEventsCard } from './monitor-events-card'
import { MonitorSettingsCard } from './monitor-settings-card'
import { WebhookSettingsCard } from './webhook-settings-card'

export function MonitorPanel() {
  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <div className="grid content-start gap-6">
        <MonitorSettingsCard />
        <MonitorEventsCard />
      </div>
      <WebhookSettingsCard />
    </div>
  )
}
