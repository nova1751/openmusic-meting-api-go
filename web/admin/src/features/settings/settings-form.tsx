import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { toast } from 'sonner'
import { FormField } from '@/components/form-field'
import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldSeparator } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { Settings, UpdateSettingsRequest } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { settingsSchema, type SettingsValues } from './schemas'

const ENV_NOTE = '已由环境变量固定'

function toValues(settings: Settings): SettingsValues {
  return {
    openmusicAuth: settings.openmusicAuth,
    backupEnabled: settings.backupEnabled,
    qishuiSignerUrl: settings.qishuiSignerUrl,
    loudnessServiceUrl: settings.loudnessServiceUrl,
    adminPath: settings.adminPath || 'admin',
  }
}

export function SettingsForm({ initial }: { initial: Settings }) {
  const form = useForm<SettingsValues>({
    resolver: zodResolver(settingsSchema),
    values: toValues(initial),
    resetOptions: { keepDirtyValues: true },
  })
  const locked = (name: keyof SettingsValues) => initial.envOverrides.includes(name)
  const note = (name: keyof SettingsValues, text: string) => (locked(name) ? `${text}（${ENV_NOTE}）` : text)

  const save = useApiMutation({
    mutationFn: (body: UpdateSettingsRequest) => api.patch<Settings>('/settings', body),
    invalidate: [keys.settings],
    success: (_, body) =>
      body.adminPath && body.adminPath !== initial.adminPath ? undefined : '设置已保存',
    onSuccess: (result, body) => {
      form.reset(toValues(result))
      if (body.adminPath && body.adminPath !== initial.adminPath) {
        const nextUrl = `/${result.adminPath}`
        toast.success(`设置已保存，管理页面已移至 ${nextUrl}`, {
          duration: 15_000,
          action: {
            label: `前往 ${nextUrl}`,
            onClick: () => {
              window.location.assign(nextUrl)
            },
          },
        })
      }
    },
  })

  function submit(values: SettingsValues) {
    // Send only what changed and is not fixed by the environment.
    const dirty = form.formState.dirtyFields
    const body = Object.fromEntries(
      Object.entries(values).filter(([name]) => dirty[name as keyof SettingsValues] && !locked(name as keyof SettingsValues)),
    ) as UpdateSettingsRequest
    save.mutate(body)
  }

  return (
    <form onSubmit={form.handleSubmit(submit)} noValidate>
      <FieldGroup>
        <FormField
          control={form.control}
          name="openmusicAuth"
          label="要求 OpenMusic 签名"
          description={note('openmusicAuth', '关闭后，接口只校验 Bearer Token，不再要求签名断言')}
          orientation="horizontal"
        >
          {field => <Switch id={field.id} checked={field.value} onCheckedChange={field.onChange} disabled={locked('openmusicAuth')} />}
        </FormField>
        <FormField
          control={form.control}
          name="backupEnabled"
          label="自动备份"
          description={note('backupEnabled', '启动时、每天零点及账号变更后创建数据库快照，保留最近 7 份')}
          orientation="horizontal"
        >
          {field => <Switch id={field.id} checked={field.value} onCheckedChange={field.onChange} disabled={locked('backupEnabled')} />}
        </FormField>
        <FieldSeparator />
        <FormField control={form.control} name="qishuiSignerUrl" label="汽水签名服务" description={note('qishuiSignerUrl', '留空时使用 QISHUI_SIGNER_URL')}>
          {field => <Input {...field} type="url" placeholder="https://" disabled={locked('qishuiSignerUrl')} />}
        </FormField>
        <FormField control={form.control} name="loudnessServiceUrl" label="响度服务" description={note('loudnessServiceUrl', '留空时使用 LOUDNESS_SERVICE_URL')}>
          {field => <Input {...field} type="url" placeholder="https://" disabled={locked('loudnessServiceUrl')} />}
        </FormField>
        <FormField
          control={form.control}
          name="adminPath"
          label="管理页面路径"
          description={note(
            'adminPath',
            '修改后需通过新路径打开本页面；如使用 Nginx/Caddy 反代，请先同步放行新路径，接口地址不变',
          )}
        >
          {field => <Input {...field} placeholder="admin" disabled={locked('adminPath')} />}
        </FormField>
        <Field orientation="horizontal">
          <Button type="submit" disabled={save.isPending || !form.formState.isDirty}>
            {save.isPending && <Spinner />}
            保存
          </Button>
        </Field>
      </FieldGroup>
    </form>
  )
}
