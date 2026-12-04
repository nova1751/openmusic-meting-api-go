import { zodResolver } from '@hookform/resolvers/zod'
import { ShieldOffIcon } from 'lucide-react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { DisableTwoFactorRequest } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { otpCode } from './schemas'

const schema = z.object({ password: z.string().min(1, '请输入管理密码'), code: otpCode })
type Values = z.infer<typeof schema>

export function TwoFactorDisableForm() {
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { password: '', code: '' } })
  const disable = useApiMutation({
    mutationFn: (body: DisableTwoFactorRequest) => api.post('/profile/2fa/disable', body),
    invalidate: [keys.twoFactor, keys.users],
    success: '双重验证已关闭',
  })

  return (
    <form onSubmit={form.handleSubmit(values => disable.mutate(values))} noValidate>
      <FieldGroup>
        <FieldDescription>关闭后，登录只需要密码。</FieldDescription>
        <FormField control={form.control} name="password" label="管理密码">
          {field => <Input {...field} type="password" autoComplete="current-password" />}
        </FormField>
        <FormField control={form.control} name="code" label="验证码">
          {field => <Input {...field} inputMode="numeric" autoComplete="one-time-code" maxLength={6} />}
        </FormField>
        <Field orientation="horizontal">
          <Button type="submit" variant="destructive" disabled={disable.isPending}>
            {disable.isPending ? <Spinner /> : <ShieldOffIcon />}
            关闭双重验证
          </Button>
        </Field>
      </FieldGroup>
    </form>
  )
}
