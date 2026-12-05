import { zodResolver } from '@hookform/resolvers/zod'
import { CheckCircle2Icon, CircleAlertIcon, ExternalLinkIcon, ShieldCheckIcon } from 'lucide-react'
import { useId, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { GuideCollapsible } from '@/components/guide-collapsible'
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
} from '@/components/ui/dialog'
import { FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, LONG_TIMEOUT_MS } from '@/lib/api'
import type { Account, CreateAccountRequest, Platform, ValidateAccountRequest, ValidateAccountResponse } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { MEMBERSHIP_LABELS, PLATFORM_VALUES } from '@/lib/types'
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

interface ManualAccountDialogProps {
  open: boolean
  initialPlatform: Platform
  onOpenChange: (open: boolean) => void
}

export function ManualAccountDialog({ open, initialPlatform, onOpenChange }: ManualAccountDialogProps) {
  const formId = useId()
  const [preview, setPreview] = useState<ValidateAccountResponse | null>(null)
  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { platform: initialPlatform, cookie: '', note: '', skipValidation: false },
  })
  const platform = useWatch({ control: form.control, name: 'platform' })
  const skipValidation = useWatch({ control: form.control, name: 'skipValidation' })

  const validate = useApiMutation({
    mutationFn: (body: ValidateAccountRequest) =>
      api.post<ValidateAccountResponse>('/accounts/validate', body, { timeoutMs: LONG_TIMEOUT_MS }),
    onSuccess: (result, variables) => {
      // Ignore stale responses if the operator already edited the cookie or switched platform.
      const current = form.getValues()
      if (variables.platform === current.platform && variables.cookie === current.cookie.trim()) {
        setPreview(result)
      }
    },
  })

  const save = useApiMutation({
    mutationFn: (body: CreateAccountRequest) => api.post<Account>('/accounts', body, { timeoutMs: LONG_TIMEOUT_MS }),
    invalidate: [keys.accounts],
    success: '音源账号已保存',
    onSuccess: () => handleOpenChange(false),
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
    validate.mutate({ platform: values.platform, cookie: values.cookie.trim() })
  }

  function handleOpenChange(next: boolean) {
    setPreview(null)
    if (!next) form.reset({ platform: initialPlatform, cookie: '', note: '', skipValidation: false })
    onOpenChange(next)
  }

  const guide = PLATFORM_COOKIE_GUIDES[platform]

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className="max-h-[90svh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>手动添加音源账号</DialogTitle>
          <DialogDescription>在本机 Chrome 登录后复制 Cookie 粘贴到下方，默认在服务端验证后保存。</DialogDescription>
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
            <GuideCollapsible key={platform} title={guide.title} defaultOpen={platform === 'qishui'}>
              <ol className="text-muted-foreground list-decimal space-y-1 pl-4">
                {guide.steps.map(step => (
                  <li key={step}>{step}</li>
                ))}
              </ol>
              {guide.note && <p className="text-muted-foreground mt-2">{guide.note}</p>}
              <div className="mt-2.5">
                <Button type="button" size="sm" variant="outline" asChild>
                  <a href={guide.loginUrl} target="_blank" rel="noopener noreferrer">
                    <ExternalLinkIcon />
                    在 Chrome 打开 {guide.loginLabel}
                  </a>
                </Button>
              </div>
            </GuideCollapsible>
            {preview && (
              <Alert variant={preview.valid ? 'default' : 'destructive'}>
                {preview.valid ? <CheckCircle2Icon /> : <CircleAlertIcon />}
                <AlertTitle className="line-clamp-none">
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
