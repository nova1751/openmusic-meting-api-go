import { zodResolver } from '@hookform/resolvers/zod'
import { ShieldCheckIcon } from 'lucide-react'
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
import { api, imageUrl } from '@/lib/api'
import type { EnableTwoFactorRequest, TwoFactorSetup as Setup } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { otpCode } from './schemas'

const schema = z.object({ code: otpCode })
type Values = z.infer<typeof schema>

/** Creates a pending secret, shows it as a QR code, then confirms it with a code. */
export function TwoFactorSetup() {
  const [setup, setSetup] = useState<{ secret: string; image: string }>()
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: { code: '' } })

  const start = useApiMutation({
    mutationFn: () => api.post<Setup>('/profile/2fa/setup'),
    onSuccess: result => setSetup({ secret: result.secret, image: imageUrl('/profile/2fa/qr') }),
  })
  const enable = useApiMutation({
    mutationFn: (body: EnableTwoFactorRequest) => api.post('/profile/2fa/enable', body),
    invalidate: [keys.twoFactor, keys.users],
    success: '双重验证已启用',
  })

  if (!setup) {
    return (
      <Button onClick={() => start.mutate()} disabled={start.isPending}>
        {start.isPending ? <Spinner /> : <ShieldCheckIcon />}
        设置双重验证
      </Button>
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
          <Button type="submit" disabled={enable.isPending}>
            {enable.isPending && <Spinner />}
            启用
          </Button>
        </Field>
      </FieldGroup>
    </form>
  )
}
