import { zodResolver } from '@hookform/resolvers/zod'
import { useId } from 'react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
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
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, segment } from '@/lib/api'
import type { UpdateUserRequest, User } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { newPassword } from '@/lib/validation'

const schema = z.object({ password: newPassword() })
type Values = z.infer<typeof schema>

interface ResetPasswordDialogProps {
  user: User
  onClose: () => void
}

export function ResetPasswordDialog({ user, onClose }: ResetPasswordDialogProps) {
  const formId = useId()
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { password: '' } })
  const reset = useApiMutation({
    mutationFn: (body: UpdateUserRequest) => api.patch<User>(`/users/${segment(user.username)}`, body),
    invalidate: [keys.users],
    success: '密码已重置，该用户需要重新登录',
    onSuccess: onClose,
  })

  return (
    <Dialog open onOpenChange={open => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>重置「{user.username}」的密码</DialogTitle>
          <DialogDescription>该用户已登录的会话会失效。</DialogDescription>
        </DialogHeader>
        <form id={formId} onSubmit={form.handleSubmit(values => reset.mutate(values))} noValidate>
          <FormField control={form.control} name="password" label="新密码" description="至少 8 位">
            {field => <PasswordInput {...field} autoComplete="new-password" autoFocus />}
          </FormField>
        </form>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">取消</Button>
          </DialogClose>
          <Button type="submit" form={formId} disabled={reset.isPending}>
            {reset.isPending && <Spinner />}
            重置密码
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
