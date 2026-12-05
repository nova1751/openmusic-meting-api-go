import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { CircleAlertIcon, MusicIcon } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { ModeToggle } from '@/components/mode-toggle'
import { OtpField } from '@/components/otp-field'
import { PasswordInput } from '@/components/password-input'
import { Alert, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader } from '@/components/ui/card'
import { Field, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { api } from '@/lib/api'
import type { LoginRequest, LoginResponse, Session } from '@/lib/api-types'
import { errorMessage } from '@/lib/utils'

const schema = z.object({
  username: z.string().trim().min(1, '请输入用户名'),
  password: z.string().min(1, '请输入密码'),
  code: z.string().trim(),
})
type Values = z.infer<typeof schema>

const OTP_PATTERN = /^\d{6}$/

interface LoginPageProps {
  onLogin: (session: Session) => void
}

export function LoginPage({ onLogin }: LoginPageProps) {
  const [needsCode, setNeedsCode] = useState(false)
  const form = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { username: '', password: '', code: '' },
  })
  const login = useMutation({
    mutationFn: (body: LoginRequest) => api.post<LoginResponse>('/session', body),
  })

  async function submit(values: Values) {
    form.clearErrors('root')
    if (needsCode && !OTP_PATTERN.test(values.code)) {
      form.setError('code', { message: values.code ? '请输入 6 位数字验证码' : '请输入双重验证码' })
      return
    }
    try {
      const result = await login.mutateAsync({ ...values, code: values.code || undefined })
      if (result.session) onLogin(result.session)
      else if (result.require2FA) setNeedsCode(true)
    } catch (cause) {
      form.setError('root', { message: errorMessage(cause) })
    }
  }

  const rootError = form.formState.errors.root?.message

  return (
    <main className="bg-muted/40 relative flex min-h-svh flex-col items-center justify-center p-6 md:p-10">
      <div className="absolute top-4 right-4 sm:top-6 sm:right-6">
        <ModeToggle />
      </div>
      <div className="flex w-full max-w-sm flex-col gap-5">
        <Card className="shadow-sm">
          <CardHeader className="text-center">
            <div className="bg-primary text-primary-foreground mx-auto mb-1 flex size-10 items-center justify-center rounded-lg">
              <MusicIcon className="size-5" />
            </div>
            <h1 className="text-xl leading-none font-semibold">音乐账号管理</h1>
            <CardDescription>登录管理账号以继续 · OpenMusic Meting</CardDescription>
          </CardHeader>
          <CardContent>
            <form onSubmit={form.handleSubmit(submit)} noValidate>
              <FieldGroup>
                {rootError && (
                  <Alert variant="destructive">
                    <CircleAlertIcon />
                    <AlertTitle className="line-clamp-none">{rootError}</AlertTitle>
                  </Alert>
                )}
                <FormField control={form.control} name="username" label="用户名">
                  {field => (
                    <Input
                      {...field}
                      autoComplete="username"
                      autoFocus
                      onChange={event => {
                        field.onChange(event)
                        if (needsCode) {
                          setNeedsCode(false)
                          form.setValue('code', '')
                          form.clearErrors('code')
                        }
                      }}
                    />
                  )}
                </FormField>
                <FormField control={form.control} name="password" label="密码">
                  {field => <PasswordInput {...field} autoComplete="current-password" />}
                </FormField>
                {needsCode && (
                  <FormField control={form.control} name="code" label="双重验证码" description="请输入验证器中的 6 位动态验证码">
                    {field => <OtpField {...field} autoFocus />}
                  </FormField>
                )}
                <Field>
                  <Button type="submit" className="w-full" disabled={login.isPending}>
                    {login.isPending && <Spinner />}
                    登录
                  </Button>
                </Field>
              </FieldGroup>
            </form>
          </CardContent>
        </Card>
        <p className="text-muted-foreground text-center text-xs">会话通过同源 HttpOnly Cookie 保护</p>
      </div>
    </main>
  )
}
