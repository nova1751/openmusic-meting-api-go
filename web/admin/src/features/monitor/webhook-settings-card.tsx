import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { SendIcon } from 'lucide-react'
import { useId } from 'react'
import { useForm } from 'react-hook-form'
import { FormField } from '@/components/form-field'
import { ResourceState } from '@/components/resource-state'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldDescription, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { UpdateWebhookRequest, Webhook } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { webhookSchema, type WebhookFormInput, type WebhookFormOutput } from './schemas'

function toInput(config: Webhook): WebhookFormInput {
  return {
    enabled: config.enabled,
    url: config.url,
    contentType: config.contentType,
    headers: JSON.stringify(config.headers ?? {}),
    bodyTemplate: config.bodyTemplate,
  }
}

export function WebhookSettingsCard() {
  const { data, error, isPending, refetch } = useQuery(queries.webhook())
  return (
    <Card className="self-start">
      <CardHeader>
        <CardTitle>Webhook 通知</CardTitle>
        <CardDescription>账号状态变化时向指定地址发送通知。</CardDescription>
      </CardHeader>
      <CardContent>
        {data ? <WebhookForm initial={data} />
          : <ResourceState loading={isPending} error={error} onRetry={() => refetch()} rows={4} />}
      </CardContent>
    </Card>
  )
}

function WebhookForm({ initial }: { initial: Webhook }) {
  const form = useForm<WebhookFormInput, unknown, WebhookFormOutput>({
    resolver: zodResolver(webhookSchema),
    defaultValues: toInput(initial),
  })
  const save = useApiMutation({
    mutationFn: (body: UpdateWebhookRequest) => api.patch<Webhook>('/webhook', body),
    invalidate: [keys.webhook],
    success: 'Webhook 设置已保存',
    onSuccess: result => form.reset(toInput(result)),
  })
  const dirty = form.formState.isDirty
  const hintId = useId()
  const test = useApiMutation({
    mutationFn: () => api.post('/webhook/test'),
    success: 'Webhook 测试消息已发送',
  })

  return (
    <form onSubmit={form.handleSubmit(values => save.mutate(values))} noValidate>
      <FieldGroup>
        <FormField control={form.control} name="enabled" label="启用通知" orientation="horizontal">
          {field => <Switch id={field.id} checked={field.value} onCheckedChange={field.onChange} />}
        </FormField>
        <FormField control={form.control} name="url" label="Webhook 地址">
          {field => <Input {...field} type="url" placeholder="https://" />}
        </FormField>
        <FormField control={form.control} name="contentType" label="内容类型">
          {field => <Input {...field} placeholder="application/json" />}
        </FormField>
        <FormField control={form.control} name="headers" label="请求头 JSON" description='例如 {"Authorization": "Bearer …"}'>
          {field => <Textarea {...field} rows={2} className="font-mono text-xs" spellCheck={false} />}
        </FormField>
        <FormField
          control={form.control}
          name="bodyTemplate"
          label="消息模板 JSON"
          description="留空时发送默认的 title / message / priority 字段"
        >
          {field => <Textarea {...field} rows={3} className="font-mono text-xs" spellCheck={false} />}
        </FormField>
        <Field orientation="horizontal">
          <Button type="submit" disabled={save.isPending}>
            {save.isPending && <Spinner />}
            保存
          </Button>
          <Button
            type="button"
            variant="outline"
            onClick={() => test.mutate()}
            // The server tests the saved settings, so unsaved edits would not be used.
            disabled={test.isPending || dirty}
            aria-describedby={dirty ? hintId : undefined}
          >
            {test.isPending ? <Spinner /> : <SendIcon />}
            发送测试通知
          </Button>
        </Field>
        {dirty && <FieldDescription id={hintId}>测试使用已保存的设置，请先保存修改。</FieldDescription>}
      </FieldGroup>
    </form>
  )
}
