import { zodResolver } from '@hookform/resolvers/zod'
import { CheckCircle2Icon, PlusIcon, ShieldCheckIcon } from 'lucide-react'
import { useId, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { PasswordInput } from '@/components/password-input'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { Account, CreateAccountRequest, ValidateAccountRequest, ValidateAccountResponse } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { MEMBERSHIP_LABELS, PLATFORM_VALUES } from '@/lib/types'
import { cn } from '@/lib/utils'
import { accountNote, cookieText } from '@/lib/validation'
import { PLATFORM_COOKIE_GUIDES } from './platform-cookie-guide'
import { PlatformSelect } from './platform-select'

const schema = z.object({
  platform: z.enum(PLATFORM_VALUES),
  cookie: z.string().trim().min(1, '请粘贴账号 Cookie').pipe(cookieText),
  note: accountNote,
  skipValidation: z.boolean(),
})
type Values = z.infer<typeof schema>
const DEFAULTS: Values = { platform: 'netease', cookie: '', note: '', skipValidation: false }

interface ManualAccountDialogProps {
  /** Show only the icon on small screens; the label stays available to screen readers. */
  compact?: boolean
}

export function ManualAccountDialog({ compact = false }: ManualAccountDialogProps) {
  const formId = useId()
  const [open, setOpen] = useState(false)
  const [preview, setPreview] = useState<ValidateAccountResponse | null>(null)
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: DEFAULTS })
  const platform = useWatch({ control: form.control, name: 'platform' })
  const skipValidation = useWatch({ control: form.control, name: 'skipValidation' })

  const validate = useApiMutation({
    mutationFn: (body: ValidateAccountRequest) => api.post<ValidateAccountResponse>('/accounts/validate', body),
    onSuccess: result => setPreview(result),
  })

  const save = useApiMutation({
    mutationFn: (body: CreateAccountRequest) => api.post<Account>('/accounts', body),
    invalidate: [keys.accounts],
    success: '音源账号已保存',
    onSuccess: () => changeOpen(false),
  })

  function submit(values: Values) {
    save.mutate({
      platform: values.platform,
      cookie: values.cookie,
      note: values.note || undefined,
      skipValidation: values.skipValidation || undefined,
    })
  }

  async function testCookie() {
    setPreview(null)
    const ok = await form.trigger(['platform', 'cookie'])
    if (!ok) return
    const values = form.getValues()
    validate.mutate({ platform: values.platform, cookie: values.cookie })
  }

  function changeOpen(next: boolean) {
    setOpen(next)
    setPreview(null)
    if (!next) form.reset(DEFAULTS)
  }

  const guide = PLATFORM_COOKIE_GUIDES[platform]

  return (
    <Dialog open={open} onOpenChange={changeOpen}>
      <DialogTrigger asChild>
        <Button size="sm" variant="outline">
          <PlusIcon />
          <span className={cn(compact && 'max-sm:sr-only')}>手动添加</span>
        </Button>
      </DialogTrigger>
      <DialogContent className="max-h-[90svh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>手动添加音源账号</DialogTitle>
          <DialogDescription>粘贴账号 Cookie，默认在服务端验证后保存。</DialogDescription>
        </DialogHeader>
        <form id={formId} onSubmit={form.handleSubmit(submit)} noValidate>
          <FieldGroup>
            <FormField control={form.control} name="platform" label="平台">
              {field => (
                <PlatformSelect
                  id={field.id}
                  aria-invalid={field['aria-invalid']}
                  value={field.value}
                  onValueChange={next => {
                    field.onChange(next)
                    setPreview(null)
                  }}
                />
              )}
            </FormField>
            <FormField control={form.control} name="cookie" label="Cookie">
              {field => (
                <PasswordInput
                  {...field}
                  autoComplete="off"
                  onChange={event => {
                    field.onChange(event)
                    if (preview) setPreview(null)
                  }}
                />
              )}
            </FormField>
            <details className="bg-muted/50 rounded-md border px-3 py-2 text-xs">
              <summary className="cursor-pointer font-medium select-none">{guide.title}</summary>
              <ol className="text-muted-foreground mt-2 list-decimal space-y-1 pl-4">
                {guide.steps.map(step => (
                  <li key={step}>{step}</li>
                ))}
              </ol>
              {guide.note && <p className="text-muted-foreground mt-2">{guide.note}</p>}
            </details>
            {preview && (
              <Alert variant={preview.valid ? 'default' : 'destructive'}>
                <CheckCircle2Icon />
                <AlertTitle>
                  {preview.valid && preview.profile
                    ? `Cookie 有效：${preview.profile.nickname || '未命名账号'}（${MEMBERSHIP_LABELS[preview.profile.membership]}）`
                    : '平台未能验证这个 Cookie'}
                </AlertTitle>
                {preview.valid && preview.profile?.userId && (
                  <AlertDescription>上游用户 ID：{preview.profile.userId}</AlertDescription>
                )}
              </Alert>
            )}
            <FormField control={form.control} name="note" label="备注" description="可选，最多 400 个字符">
              {field => <Input {...field} />}
            </FormField>
            <FormField
              control={form.control}
              name="skipValidation"
              label="跳过上游验证直接保存"
              description="仅在上游接口临时不可达时使用；稍后可在列表中手动验证"
              orientation="horizontal"
            >
              {field => <Switch id={field.id} checked={field.value} onCheckedChange={field.onChange} />}
            </FormField>
          </FieldGroup>
        </form>
        <DialogFooter className="gap-2 sm:justify-between">
          <Button type="button" variant="secondary" onClick={testCookie} disabled={validate.isPending || save.isPending}>
            {validate.isPending ? <Spinner /> : <ShieldCheckIcon />}
            测试验证
          </Button>
          <div className="flex flex-col-reverse gap-2 sm:flex-row">
            <DialogClose asChild>
              <Button variant="outline">取消</Button>
            </DialogClose>
            <Button type="submit" form={formId} disabled={save.isPending}>
              {save.isPending && <Spinner />}
              {skipValidation ? '直接保存' : '验证并保存'}
            </Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
