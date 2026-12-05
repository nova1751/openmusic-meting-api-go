import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { OtpField } from '@/components/otp-field'
import { PasswordInput } from '@/components/password-input'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { useSession } from '@/hooks/use-session'
import { api, ApiError, setCsrfToken } from '@/lib/api'
import type { ChangeUsernameRequest, Session } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { username } from '@/lib/validation'
import { otpCode } from './schemas'

const baseSchema = z.object({
  newUsername: username,
  currentPassword: z.string().min(1, '请输入当前密码'),
  code: z.string().trim(),
})
const withCode = baseSchema.extend({ code: otpCode })
type Values = z.infer<typeof baseSchema>

export function UsernameCard({ requireCode }: { requireCode: boolean }) {
  const session = useSession()
  const queryClient = useQueryClient()
  const form = useForm<Values>({
    resolver: zodResolver(requireCode ? withCode : baseSchema),
    defaultValues: { newUsername: session?.username ?? '', currentPassword: '', code: '' },
  })

  useEffect(() => {
    form.clearErrors('code')
  }, [form, requireCode])

  const change = useApiMutation({
    mutationFn: (body: ChangeUsernameRequest) => api.put<Session>('/profile/username', body),
    invalidate: [keys.users],
    success: '用户名已更新，其他设备上的登录已失效',
    onSuccess: next => {
      setCsrfToken(next.csrf)
      queryClient.setQueryData(keys.session, next)
      form.reset({ newUsername: next.username, currentPassword: '', code: '' })
    },
    onError: error => {
      if (error instanceof ApiError && error.status === 403) {
        void queryClient.invalidateQueries({ queryKey: keys.twoFactor })
      }
    },
  })

  function submit(values: Values) {
    if (values.newUsername === session?.username) {
      form.setError('newUsername', { message: '新用户名不能与当前用户名相同' })
      return
    }
    change.mutate({ ...values, code: values.code || undefined })
  }

  return (
    <Card className="self-start">
      <CardHeader>
        <CardTitle>修改用户名</CardTitle>
        <CardDescription>修改后需要输入当前密码验证，其他设备上的登录会失效。</CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={form.handleSubmit(submit)} noValidate>
          <FieldGroup>
            <FormField control={form.control} name="newUsername" label="新用户名">
              {field => <Input {...field} autoComplete="username" />}
            </FormField>
            <FormField control={form.control} name="currentPassword" label="当前密码">
              {field => <PasswordInput {...field} autoComplete="current-password" />}
            </FormField>
            {requireCode && (
              <FormField control={form.control} name="code" label="双重验证码">
                {field => <OtpField {...field} />}
              </FormField>
            )}
            <Field orientation="horizontal">
              <Button type="submit" disabled={change.isPending}>
                {change.isPending && <Spinner />}
                更新用户名
              </Button>
            </Field>
          </FieldGroup>
        </form>
      </CardContent>
    </Card>
  )
}
