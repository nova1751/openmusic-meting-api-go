import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { CircleAlertIcon, MusicIcon } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { ModeToggle } from '@/components/mode-toggle'
import { PasswordInput } from '@/components/password-input'
import { Alert, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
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
    <div className="bg-muted/40 relative min-h-svh">
      <header className="absolute inset-x-0 top-0 flex h-14 items-center justify-between px-4 sm:px-6">
        <div className="flex items-center gap-2 text-sm font-medium">
          <div className="bg-primary text-primary-foreground flex size-6 items-center justify-center rounded-md">
            <MusicIcon className="size-3.5" />
          </div>
          <span>OpenMusic</span>
        </div>
        <ModeToggle />
      </header>
      <main className="flex min-h-svh items-center justify-center p-4 pt-16 sm:p-6">
        <Card className="w-full max-w-sm shadow-sm">
          <CardHeader className="text-center">
            <div className="bg-primary/10 text-primary mx-auto mb-1 flex size-10 items-center justify-center rounded-lg">
              <MusicIcon className="size-5" />
            </div>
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
                  {field => <PasswordInput {...field} autoComplete="current-password" />}
                </FormField>
                {needsCode && (
                  <FormField control={form.control} name="code" label="双重验证码" description="请输入验证器中的 6 位验证码">
                    {field => <Input {...field} inputMode="numeric" autoComplete="one-time-code" autoFocus />}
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
          <CardFooter className="text-muted-foreground justify-center border-t pt-4 text-xs">
            会话通过同源 HttpOnly Cookie 保护
          </CardFooter>
        </Card>
      </main>
    </div>
  )
}
