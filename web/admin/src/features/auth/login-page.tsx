import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { CircleAlertIcon, MusicIcon } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { Alert, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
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
    if (needsCode && !values.code) {
      form.setError('code', { message: '请输入双重验证码' })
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
    <main className="bg-muted flex min-h-svh flex-col items-center justify-center gap-6 p-6 md:p-10">
      <div className="flex w-full max-w-sm flex-col gap-6">
        <div className="flex items-center gap-2 self-center font-medium">
          <div className="bg-primary text-primary-foreground flex size-6 items-center justify-center rounded-md">
            <MusicIcon className="size-4" />
          </div>
          OpenMusic
        </div>
        <Card>
          <CardHeader className="text-center">
            <CardTitle className="text-xl">音乐账号管理</CardTitle>
            <CardDescription>登录管理账号以继续</CardDescription>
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
                  {field => <Input {...field} autoComplete="username" autoFocus />}
                </FormField>
                <FormField control={form.control} name="password" label="密码">
                  {field => <Input {...field} type="password" autoComplete="current-password" />}
                </FormField>
                {needsCode && (
                  <FormField control={form.control} name="code" label="双重验证码" description="请输入验证器中的 6 位验证码">
                    {field => <Input {...field} inputMode="numeric" autoComplete="one-time-code" autoFocus />}
                  </FormField>
                )}
                <Field>
                  <Button type="submit" disabled={login.isPending}>
                    {login.isPending && <Spinner />}
                    登录
                  </Button>
                </Field>
              </FieldGroup>
            </form>
          </CardContent>
        </Card>
      </div>
    </main>
  )
}
