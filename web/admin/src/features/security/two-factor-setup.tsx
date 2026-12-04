import { zodResolver } from '@hookform/resolvers/zod'
import { RefreshCwIcon, ShieldCheckIcon } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { Button } from '@/components/ui/button'
import { Field, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Item, ItemContent, ItemDescription, ItemMedia, ItemTitle } from '@/components/ui/item'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, ApiError, imageUrl } from '@/lib/api'
import type { EnableTwoFactorRequest, TwoFactorSetup as Setup } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { otpCode } from './schemas'

const schema = z.object({ code: otpCode })
type Values = z.infer<typeof schema>

/** Wrong codes the server accepts before it discards the pending secret (auth.go totpAttempts). */
const MAX_SETUP_ATTEMPTS = 5
/** The server's reply once the pending secret is gone. */
const SETUP_DISCARDED = '请先生成双重验证密钥'

/** Creates a pending secret, shows it as a QR code, then confirms it with a code. */
export function TwoFactorSetup() {
  const [setup, setSetup] = useState<{ secret: string; image: string }>()
  const [failures, setFailures] = useState(0)
  const [expired, setExpired] = useState('')
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { code: '' } })

  const start = useApiMutation({
    mutationFn: () => api.post<Setup>('/profile/2fa/setup'),
    onSuccess: result => {
      setSetup({ secret: result.secret, image: imageUrl('/profile/2fa/qr') })
      setFailures(0)
      setExpired('')
      form.reset({ code: '' })
    },
  })
  const enable = useApiMutation({
    mutationFn: (body: EnableTwoFactorRequest) => api.post('/profile/2fa/enable', body),
    invalidate: [keys.twoFactor, keys.users],
    success: '双重验证已启用',
    onError: error => {
      if (!(error instanceof ApiError) || error.status !== 400) return
      const discarded = error.message === SETUP_DISCARDED
      const count = failures + 1
      setFailures(count)
      if (!discarded && count < MAX_SETUP_ATTEMPTS) return
      // The server has dropped this secret, so no code for it can succeed.
      setSetup(undefined)
      setExpired(discarded ? '密钥已失效，请重新生成。' : '验证码错误次数过多，密钥已失效，请重新生成。')
      return true
    },
  })

  if (!setup) {
    return (
      <div className="flex flex-col items-start gap-3">
        {expired && (
          <p role="alert" className="text-destructive text-sm">{expired}</p>
        )}
        <Button onClick={() => start.mutate()} disabled={start.isPending}>
          {start.isPending ? <Spinner /> : <ShieldCheckIcon />}
          {expired ? '重新生成密钥' : '设置双重验证'}
        </Button>
      </div>
    )
  }

  return (
    <form onSubmit={form.handleSubmit(values => enable.mutate(values))} noValidate>
      <FieldGroup>
        <Item variant="outline" className="items-start">
          <ItemMedia variant="image" className="size-32 rounded-md bg-white p-1.5">
            <img src={setup.image} alt="双重验证二维码" width={128} height={128} />
          </ItemMedia>
          <ItemContent>
            <ItemTitle>使用验证器扫描二维码</ItemTitle>
            <ItemDescription className="line-clamp-none">或手动输入密钥：</ItemDescription>
            <code className="bg-muted rounded px-2 py-1 font-mono text-xs break-all select-all">{setup.secret}</code>
          </ItemContent>
        </Item>
        <FormField control={form.control} name="code" label="验证码">
          {field => <Input {...field} inputMode="numeric" autoComplete="one-time-code" maxLength={6} autoFocus />}
        </FormField>
        <Field orientation="horizontal">
          <Button type="submit" disabled={enable.isPending || start.isPending}>
            {enable.isPending && <Spinner />}
            启用
          </Button>
          <Button type="button" variant="outline" onClick={() => start.mutate()} disabled={enable.isPending || start.isPending}>
            {start.isPending ? <Spinner /> : <RefreshCwIcon />}
            重新生成
          </Button>
        </Field>
      </FieldGroup>
    </form>
  )
}
