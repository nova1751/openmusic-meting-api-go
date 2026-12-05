import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { PlayIcon } from 'lucide-react'
import { useForm } from 'react-hook-form'
import { FormField } from '@/components/form-field'
import { ResourceState } from '@/components/resource-state'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, ApiError } from '@/lib/api'
import type { Monitor, UpdateMonitorRequest } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { MonitorStatusLine } from './monitor-status'
import { monitorSchema, type MonitorFormInput, type MonitorFormOutput } from './schemas'

export function MonitorSettingsCard() {
  const { data, error, isPending, refetch } = useQuery(queries.monitor())
  return (
    <Card>
      <CardHeader>
        <CardTitle>账号监测</CardTitle>
        <CardDescription>定期检查已启用的音源账号，发现失效或会员过期时记录并通知。</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-6">
        <MonitorStatusLine />
        {data ? <MonitorForm initial={data} />
          : <ResourceState loading={isPending} error={error} onRetry={() => refetch()} rows={2} />}
      </CardContent>
    </Card>
  )
}

const toInput = (monitor: Monitor): MonitorFormInput => ({ enabled: monitor.enabled, interval: String(monitor.interval) })

function MonitorForm({ initial }: { initial: Monitor }) {
  const form = useForm<MonitorFormInput, unknown, MonitorFormOutput>({
    resolver: zodResolver(monitorSchema),
    values: toInput(initial),
    resetOptions: { keepDirtyValues: true },
  })
  const status = useQuery(queries.monitorStatus())
  const queryClient = useQueryClient()

  const save = useApiMutation({
    mutationFn: (body: UpdateMonitorRequest) => api.patch<Monitor>('/monitor', body),
    invalidate: [keys.monitor],
    exactInvalidate: true,
    success: '监测设置已保存',
    onSuccess: result => form.reset(toInput(result)),
  })
  // The server answers 202 and checks in the background; the status query
  // then polls until it finishes, and useMonitorCompletion refreshes the lists.
  const check = useApiMutation({
    mutationFn: () => api.post('/monitor/check'),
    invalidate: [keys.monitorStatus],
    success: '已开始检查账号',
    onError: error => {
      // 409: a check is already running, so show its progress.
      if (error instanceof ApiError && error.status === 409) void queryClient.invalidateQueries({ queryKey: keys.monitorStatus })
    },
  })
  const checking = check.isPending || status.data?.checking === true

  return (
    <form onSubmit={form.handleSubmit(values => save.mutate(values))} noValidate>
      <FieldGroup>
        <FormField control={form.control} name="enabled" label="启用定期检查" orientation="horizontal">
          {field => <Switch id={field.id} checked={field.value} onCheckedChange={field.onChange} />}
        </FormField>
        <FormField control={form.control} name="interval" label="检查间隔（分钟）" description="5 – 1440 分钟">
          {field => <Input {...field} type="number" min={5} max={1440} inputMode="numeric" />}
        </FormField>
        <Field orientation="horizontal">
          <Button type="submit" disabled={save.isPending}>
            {save.isPending && <Spinner />}
            保存
          </Button>
          <Button type="button" variant="outline" onClick={() => check.mutate()} disabled={checking}>
            {checking ? <Spinner /> : <PlayIcon />}
            立即检查
          </Button>
        </Field>
      </FieldGroup>
    </form>
  )
}
