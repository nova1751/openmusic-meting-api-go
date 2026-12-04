import { zodResolver } from '@hookform/resolvers/zod'
import { PlusIcon } from 'lucide-react'
import { useId, useState } from 'react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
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
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { Account, CreateAccountRequest } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { accountNote, cookieText } from '@/lib/validation'
import { PLATFORM_VALUES } from '@/lib/types'
import { cn } from '@/lib/utils'
import { PlatformSelect } from './platform-select'

const schema = z.object({
  platform: z.enum(PLATFORM_VALUES),
  cookie: z.string().trim().min(1, '请粘贴账号 Cookie').pipe(cookieText),
  note: accountNote,
})
type Values = z.infer<typeof schema>
const DEFAULTS: Values = { platform: 'netease', cookie: '', note: '' }

interface ManualAccountDialogProps {
  /** Show only the icon on small screens; the label stays available to screen readers. */
  compact?: boolean
}

export function ManualAccountDialog({ compact = false }: ManualAccountDialogProps) {
  const formId = useId()
  const [open, setOpen] = useState(false)
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: DEFAULTS })
  const save = useApiMutation({
    mutationFn: (body: CreateAccountRequest) => api.post<Account>('/accounts', body),
    invalidate: [keys.accounts],
    success: '音源账号已保存',
    onSuccess: () => changeOpen(false),
  })

  function submit(values: Values) {
    save.mutate({ ...values, note: values.note || undefined })
  }

  function changeOpen(next: boolean) {
    setOpen(next)
    if (!next) form.reset(DEFAULTS)
  }

  return (
    <Dialog open={open} onOpenChange={changeOpen}>
      <DialogTrigger asChild>
        <Button size="sm" variant="outline">
          <PlusIcon />
          <span className={cn(compact && 'max-sm:sr-only')}>手动添加</span>
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>手动添加音源账号</DialogTitle>
          <DialogDescription>粘贴账号 Cookie，服务器验证通过后保存。</DialogDescription>
        </DialogHeader>
        <form id={formId} onSubmit={form.handleSubmit(submit)} noValidate>
          <FieldGroup>
            <FormField control={form.control} name="platform" label="平台">
              {field => <PlatformSelect id={field.id} aria-invalid={field['aria-invalid']} value={field.value} onValueChange={field.onChange} />}
            </FormField>
            <FormField control={form.control} name="cookie" label="Cookie">
              {field => <Input {...field} type="password" autoComplete="off" />}
            </FormField>
            <FormField control={form.control} name="note" label="备注" description="可选，最多 400 个字符">
              {field => <Input {...field} />}
            </FormField>
          </FieldGroup>
        </form>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">取消</Button>
          </DialogClose>
          <Button type="submit" form={formId} disabled={save.isPending}>
            {save.isPending && <Spinner />}
            验证并保存
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
