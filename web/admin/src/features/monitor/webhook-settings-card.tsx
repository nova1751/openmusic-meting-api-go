import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { SendIcon } from 'lucide-react'
import { useId, useRef } from 'react'
import { useForm } from 'react-hook-form'
import { FormField } from '@/components/form-field'
import { ResourceState } from '@/components/resource-state'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldDescription, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { UpdateWebhookRequest, Webhook } from '@/lib/api-types'
import { keys, queries } from '@/lib/queries'
import { webhookSchema, type WebhookFormInput, type WebhookFormOutput } from './schemas'

const WEBHOOK_VARS = ['{{title}}', '{{message}}', '{{priority}}', '{{event}}', '{{time}}'] as const

const WEBHOOK_PRESETS: { label: string; template: string }[] = [
  {
    label: '飞书',
    template: JSON.stringify({ msg_type: 'text', content: { text: '{{title}}\n{{message}}\n时间：{{time}}' } }, null, 2),
  },
  {
    label: '钉钉',
    template: JSON.stringify({ msgtype: 'text', text: { content: '{{title}}\n{{message}}' } }, null, 2),
  },
  {
    label: '企业微信',
    template: JSON.stringify({ msgtype: 'text', text: { content: '{{title}}\n{{message}}' } }, null, 2),
  },
  {
    label: 'Bark / Gotify',
    template: JSON.stringify({ title: '{{title}}', body: '{{message}}', event: '{{event}}' }, null, 2),
  },
]

function formatHeaders(headers: Record<string, string> | undefined): string {
  const entries = headers ?? {}
  return Object.keys(entries).length > 0 ? JSON.stringify(entries, null, 2) : '{}'
}

function toInput(config: Webhook): WebhookFormInput {
  return {
    enabled: config.enabled,
    url: config.url,
    contentType: config.contentType || 'application/json',
    headers: formatHeaders(config.headers),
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
        {data ? (
          <WebhookForm initial={data} />
        ) : (
          <ResourceState loading={isPending} error={error} onRetry={() => refetch()} rows={4} />
        )}
      </CardContent>
    </Card>
  )
}

function WebhookForm({ initial }: { initial: Webhook }) {
  const templateRef = useRef<HTMLTextAreaElement | null>(null)
  const form = useForm<WebhookFormInput, unknown, WebhookFormOutput>({
    resolver: zodResolver(webhookSchema),
    values: toInput(initial),
    resetOptions: { keepDirtyValues: true },
  })
  const save = useApiMutation({
    mutationFn: (body: UpdateWebhookRequest) => api.patch<Webhook>('/webhook', body),
    invalidate: [keys.webhook],
    success: 'Webhook 设置已保存',
    onSuccess: result => form.reset(toInput(result)),
  })
  const dirty = form.formState.isDirty
  const hasSavedUrl = initial.url.trim() !== ''
  const hintId = useId()
  const test = useApiMutation({
    mutationFn: () => api.post('/webhook/test'),
    success: 'Webhook 测试消息已发送',
  })

  function applyPreset(template: string) {
    form.setValue('bodyTemplate', template, { shouldDirty: true, shouldValidate: true })
  }

  function insertVar(variable: string) {
    const current = form.getValues('bodyTemplate')
    const el = templateRef.current
    if (!current.trim()) {
      const next = JSON.stringify({ text: variable }, null, 2)
      form.setValue('bodyTemplate', next, { shouldDirty: true, shouldValidate: true })
      return
    }
    const start = el?.selectionStart ?? current.length
    const end = el?.selectionEnd ?? start
    // If caret is at the very end outside a JSON object, insert before the last quote when possible.
    let insertAt = start
    let replaceEnd = end
    if (start === end && start === current.length && current.trimEnd().endsWith('}')) {
      const lastQuote = current.lastIndexOf('"')
      if (lastQuote > 0) {
        insertAt = lastQuote
        replaceEnd = lastQuote
      }
    }
    const next = `${current.slice(0, insertAt)}${variable}${current.slice(replaceEnd)}`
    form.setValue('bodyTemplate', next, { shouldDirty: true, shouldValidate: true })
    if (el) {
      const cursor = insertAt + variable.length
      requestAnimationFrame(() => {
        el.focus()
        el.setSelectionRange(cursor, cursor)
      })
    }
  }

  return (
    <form onSubmit={form.handleSubmit(values => save.mutate(values))} noValidate>
      <FieldGroup>
        <FormField control={form.control} name="enabled" label="启用通知" orientation="horizontal">
          {field => <Switch id={field.id} checked={field.value} onCheckedChange={field.onChange} />}
        </FormField>
        <FormField control={form.control} name="url" label="Webhook 地址">
          {field => <Input {...field} type="url" placeholder="https://" />}
        </FormField>
        <FormField control={form.control} name="contentType" label="内容类型" description="根据目标通知服务要求选择">
          {field => (
            <Select value={field.value} onValueChange={field.onChange}>
              <SelectTrigger id={field.id} aria-invalid={field['aria-invalid']} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="application/json">application/json</SelectItem>
                <SelectItem value="application/x-www-form-urlencoded">application/x-www-form-urlencoded</SelectItem>
              </SelectContent>
            </Select>
          )}
        </FormField>
        <FormField control={form.control} name="headers" label="请求头 JSON" description='例如 {"Authorization": "Bearer …"}'>
          {field => <Textarea {...field} rows={2} className="font-mono text-xs" spellCheck={false} />}
        </FormField>
        <FormField
          control={form.control}
          name="bodyTemplate"
          label="消息模板 JSON"
          description="留空时发送默认的 title / message / priority 字段；点击变量将在光标处插入"
        >
          {field => (
            <div className="flex flex-col gap-2">
              <Textarea
                {...field}
                ref={node => {
                  field.ref(node)
                  templateRef.current = node
                }}
                rows={4}
                className="font-mono text-xs"
                spellCheck={false}
              />
              <div className="flex flex-wrap items-center gap-1.5 text-xs">
                <span className="text-muted-foreground">快捷模板：</span>
                {WEBHOOK_PRESETS.map(preset => (
                  <Button
                    key={preset.label}
                    type="button"
                    size="xs"
                    variant="outline"
                    onClick={() => applyPreset(preset.template)}
                  >
                    {preset.label}
                  </Button>
                ))}
              </div>
              <div className="flex flex-wrap items-center gap-1 text-xs">
                <span className="text-muted-foreground">插入变量：</span>
                {WEBHOOK_VARS.map(variable => (
                  <Button
                    key={variable}
                    type="button"
                    size="xs"
                    variant="ghost"
                    className="h-5 px-1.5 font-mono text-[11px]"
                    onClick={() => insertVar(variable)}
                  >
                    {variable}
                  </Button>
                ))}
              </div>
            </div>
          )}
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
            // The server tests the saved settings, so unsaved edits or an empty saved URL cannot succeed.
            disabled={test.isPending || dirty || !hasSavedUrl}
            aria-describedby={dirty || !hasSavedUrl ? hintId : undefined}
          >
            {test.isPending ? <Spinner /> : <SendIcon />}
            发送测试通知
          </Button>
        </Field>
        {dirty ? (
          <FieldDescription id={hintId}>测试使用已保存的设置，请先保存修改。</FieldDescription>
        ) : !hasSavedUrl ? (
          <FieldDescription id={hintId}>请先保存有效的 Webhook 地址后再发送测试通知。</FieldDescription>
        ) : null}
      </FieldGroup>
    </form>
  )
}
