import { zodResolver } from '@hookform/resolvers/zod'
import { ExternalLinkIcon } from 'lucide-react'
import { useId } from 'react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { GuideCollapsible } from '@/components/guide-collapsible'
import { PasswordInput } from '@/components/password-input'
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
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, segment } from '@/lib/api'
import type { Account, UpdateAccountRequest } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { platformLabel } from '@/lib/types'
import { accountNote, cookieText } from '@/lib/validation'
import { PLATFORM_COOKIE_GUIDES } from './platform-cookie-guide'

const schema = z.object({
  note: accountNote,
  // Empty keeps the current credential.
  cookie: z.string().trim().pipe(z.union([z.literal(''), cookieText])),
})
type Values = z.infer<typeof schema>

interface EditAccountDialogProps {
  account: Account
  onClose: () => void
}

/** Edits the note and optionally replaces the credential, which is verified first. */
export function EditAccountDialog({ account, onClose }: EditAccountDialogProps) {
  const formId = useId()
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { note: account.note, cookie: '' } })
  const save = useApiMutation({
    mutationFn: (body: UpdateAccountRequest) => api.patch<Account>(`/accounts/${segment(account.id)}`, body),
    invalidate: [keys.accounts],
    success: '账号已更新',
    onSuccess: onClose,
  })

  function submit(values: Values) {
    save.mutate({ note: values.note, cookie: values.cookie || undefined })
  }

  const guide = PLATFORM_COOKIE_GUIDES[account.platform]

  return (
    <Dialog open onOpenChange={open => !open && onClose()}>
      <DialogContent className="max-h-[90svh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>编辑音源账号</DialogTitle>
          <DialogDescription>
            {platformLabel(account.platform)} · {account.nickname || '未命名账号'}
          </DialogDescription>
        </DialogHeader>
        <form id={formId} onSubmit={form.handleSubmit(submit)} noValidate>
          <FieldGroup>
            <FormField control={form.control} name="note" label="备注" description="最多 400 个字符">
              {field => <Input {...field} />}
            </FormField>
            <FormField control={form.control} name="cookie" label="新 Cookie" description="留空则保留当前凭据；填写后服务器会先验证">
              {field => <PasswordInput {...field} autoComplete="off" />}
            </FormField>
            <GuideCollapsible title={guide.title}>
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
          </FieldGroup>
        </form>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">取消</Button>
          </DialogClose>
          <Button type="submit" form={formId} disabled={save.isPending}>
            {save.isPending && <Spinner />}
            保存
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
