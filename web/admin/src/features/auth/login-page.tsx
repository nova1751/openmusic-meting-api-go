import { useMutation } from '@tanstack/react-query'
import { CircleAlertIcon, MusicIcon } from 'lucide-react'
import { type FormEvent, useId, useState } from 'react'
import { ModeToggle } from '@/components/mode-toggle'
import { OtpField } from '@/components/otp-field'
import { PasswordInput } from '@/components/password-input'
import { Alert, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader } from '@/components/ui/card'
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { api } from '@/lib/api'
import type { LoginRequest, LoginResponse, Session } from '@/lib/api-types'
import { errorMessage } from '@/lib/utils'

const OTP_PATTERN = /^\d{6}$/

interface FieldErrors {
  username?: string
  password?: string
  code?: string
  root?: string
}

interface LoginPageProps {
  onLogin: (session: Session) => void
}

export function LoginPage({ onLogin }: LoginPageProps) {
  const baseId = useId()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [needsCode, setNeedsCode] = useState(false)
  const [errors, setErrors] = useState<FieldErrors>({})

  const login = useMutation({
    mutationFn: (body: LoginRequest) => api.post<LoginResponse>('/session', body),
  })

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const trimmedUser = username.trim()
    const trimmedCode = code.trim()
    const nextErrors: FieldErrors = {}
    if (!trimmedUser) nextErrors.username = '请输入用户名'
    if (!password) nextErrors.password = '请输入密码'
    if (needsCode && !OTP_PATTERN.test(trimmedCode)) {
      nextErrors.code = trimmedCode ? '请输入 6 位数字验证码' : '请输入双重验证码'
    }
    if (nextErrors.username || nextErrors.password || nextErrors.code) {
      setErrors(nextErrors)
      return
    }
    setErrors({})
    try {
      const result = await login.mutateAsync({
        username: trimmedUser,
        password,
        code: trimmedCode || undefined,
      })
      if (result.session) onLogin(result.session)
      else if (result.require2FA) setNeedsCode(true)
    } catch (cause) {
      setErrors({ root: errorMessage(cause) })
    }
  }

  const userId = `${baseId}-username`
  const passId = `${baseId}-password`
  const codeId = `${baseId}-code`
  const userErrId = `${userId}-error`
  const passErrId = `${passId}-error`
  const codeDescId = `${codeId}-description`
  const codeErrId = `${codeId}-error`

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
            <form onSubmit={handleSubmit} noValidate>
              <FieldGroup>
                {errors.root && (
                  <Alert variant="destructive">
                    <CircleAlertIcon />
                    <AlertTitle className="line-clamp-none">{errors.root}</AlertTitle>
                  </Alert>
                )}
                <Field data-invalid={!!errors.username}>
                  <FieldLabel htmlFor={userId}>用户名</FieldLabel>
                  <Input
                    id={userId}
                    name="username"
                    value={username}
                    autoComplete="username"
                    autoFocus
                    aria-invalid={!!errors.username}
                    aria-describedby={errors.username ? userErrId : undefined}
                    onChange={event => {
                      setUsername(event.target.value)
                      if (errors.username || errors.root) {
                        setErrors(prev => ({ ...prev, username: undefined, root: undefined }))
                      }
                      if (needsCode) {
                        setNeedsCode(false)
                        setCode('')
                        setErrors(prev => ({ ...prev, code: undefined }))
                      }
                    }}
                  />
                  {errors.username && <FieldError id={userErrId} errors={[{ message: errors.username }]} />}
                </Field>
                <Field data-invalid={!!errors.password}>
                  <FieldLabel htmlFor={passId}>密码</FieldLabel>
                  <PasswordInput
                    id={passId}
                    name="password"
                    value={password}
                    autoComplete="current-password"
                    aria-invalid={!!errors.password}
                    aria-describedby={errors.password ? passErrId : undefined}
                    onChange={event => {
                      setPassword(event.target.value)
                      if (errors.password || errors.root) {
                        setErrors(prev => ({ ...prev, password: undefined, root: undefined }))
                      }
                    }}
                  />
                  {errors.password && <FieldError id={passErrId} errors={[{ message: errors.password }]} />}
                </Field>
                {needsCode && (
                  <Field data-invalid={!!errors.code}>
                    <FieldLabel htmlFor={codeId}>双重验证码</FieldLabel>
                    <OtpField
                      id={codeId}
                      name="code"
                      value={code}
                      autoFocus
                      aria-invalid={!!errors.code}
                      aria-describedby={errors.code ? `${codeDescId} ${codeErrId}` : codeDescId}
                      onChange={value => {
                        setCode(value)
                        if (errors.code || errors.root) {
                          setErrors(prev => ({ ...prev, code: undefined, root: undefined }))
                        }
                      }}
                    />
                    <FieldDescription id={codeDescId}>请输入验证器中的 6 位动态验证码</FieldDescription>
                    {errors.code && <FieldError id={codeErrId} errors={[{ message: errors.code }]} />}
                  </Field>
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
