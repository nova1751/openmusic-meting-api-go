import { zodResolver } from '@hookform/resolvers/zod'
import { useId } from 'react'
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
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, segment } from '@/lib/api'
import type { UpdateUserRequest, User } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { username } from '@/lib/validation'

const schema = z.object({ username })
type Values = z.infer<typeof schema>

interface RenameUserDialogProps {
  user: User
  onClose: () => void
}

export function RenameUserDialog({ user, onClose }: RenameUserDialogProps) {
  const formId = useId()
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { username: user.username } })
  const rename = useApiMutation({
    mutationFn: (body: UpdateUserRequest) => api.patch<User>(`/users/${segment(user.username)}`, body),
    invalidate: [keys.users],
    success: '用户名已更新，该用户需要重新登录',
    onSuccess: onClose,
  })

  function submit(values: Values) {
    if (values.username === user.username) {
      form.setError('username', { message: '新用户名不能与当前用户名相同' })
      return
    }
    rename.mutate({ username: values.username })
  }

  return (
    <Dialog open onOpenChange={open => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>修改「{user.username}」的用户名</DialogTitle>
          <DialogDescription>修改后该用户已登录的会话会失效，需使用新用户名登录。</DialogDescription>
        </DialogHeader>
        <form id={formId} onSubmit={form.handleSubmit(submit)} noValidate>
          <FormField control={form.control} name="username" label="新用户名">
            {field => <Input {...field} autoComplete="off" autoFocus />}
          </FormField>
        </form>
        <DialogFooter>
          <DialogClose asChild>
            <Button variant="outline">取消</Button>
          </DialogClose>
          <Button type="submit" form={formId} disabled={rename.isPending}>
            {rename.isPending && <Spinner />}
            保存
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
