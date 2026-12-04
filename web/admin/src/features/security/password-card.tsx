import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { PasswordInput } from '@/components/password-input'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { ChangePasswordRequest } from '@/lib/api-types'
import { newPassword } from '@/lib/validation'
import { otpCode } from './schemas'

const baseSchema = z.object({
  currentPassword: z.string().min(1, '请输入当前密码'),
  newPassword: newPassword('新密码'),
  code: z.string().trim(),
})
const withCode = baseSchema.extend({ code: otpCode })
type Values = z.infer<typeof baseSchema>
const DEFAULTS: Values = { currentPassword: '', newPassword: '', code: '' }

export function PasswordCard({ requireCode }: { requireCode: boolean }) {
  const form = useForm<Values>({
    resolver: zodResolver(requireCode ? withCode : baseSchema),
    defaultValues: DEFAULTS,
  })

  useEffect(() => {
    form.clearErrors('code')
  }, [form, requireCode])

  const change = useApiMutation({
    mutationFn: (body: ChangePasswordRequest) => api.put('/profile/password', body),
    success: '管理密码已更新，其他设备上的登录已失效',
    onSuccess: () => form.reset(DEFAULTS),
  })

  const submit = (values: Values) => change.mutate({ ...values, code: values.code || undefined })

  return (
    <Card className="self-start">
      <CardHeader>
        <CardTitle>修改管理密码</CardTitle>
        <CardDescription>修改后，其他设备上的登录会失效。</CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={form.handleSubmit(submit)} noValidate>
          <FieldGroup>
            <FormField control={form.control} name="currentPassword" label="当前密码">
              {field => <PasswordInput {...field} autoComplete="current-password" />}
            </FormField>
            <FormField control={form.control} name="newPassword" label="新密码" description="至少 8 位">
              {field => <PasswordInput {...field} autoComplete="new-password" />}
            </FormField>
            {requireCode && (
              <FormField control={form.control} name="code" label="双重验证码">
                {field => <Input {...field} inputMode="numeric" autoComplete="one-time-code" maxLength={6} />}
              </FormField>
            )}
            <Field orientation="horizontal">
              <Button type="submit" disabled={change.isPending}>
                {change.isPending && <Spinner />}
                更新密码
              </Button>
            </Field>
          </FieldGroup>
        </form>
      </CardContent>
    </Card>
  )
}
