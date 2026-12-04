import { zodResolver } from '@hookform/resolvers/zod'
import { useId } from 'react'
import { useForm } from 'react-hook-form'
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
import type { Token, UpdateTokenRequest } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { tokenNameSchema, type TokenNameValues } from './schemas'

interface RenameTokenDialogProps {
  token: Token
  onClose: () => void
}

export function RenameTokenDialog({ token, onClose }: RenameTokenDialogProps) {
  const formId = useId()
  const form = useForm<TokenNameValues>({ resolver: zodResolver(tokenNameSchema), defaultValues: { name: token.name } })
  const rename = useApiMutation({
    mutationFn: (body: UpdateTokenRequest) => api.patch<Token>(`/tokens/${segment(token.id)}`, body),
    invalidate: [keys.tokens],
    success: 'Token 已重命名',
    onSuccess: onClose,
  })

  return (
    <Dialog open onOpenChange={open => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>重命名 Token</DialogTitle>
          <DialogDescription>名称仅用于区分用途，不影响 Token 本身。</DialogDescription>
        </DialogHeader>
        <form id={formId} onSubmit={form.handleSubmit(values => rename.mutate(values))} noValidate>
          <FormField control={form.control} name="name" label="名称">
            {field => <Input {...field} autoFocus />}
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
