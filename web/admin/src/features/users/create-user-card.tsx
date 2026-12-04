import { zodResolver } from '@hookform/resolvers/zod'
import { PlusIcon } from 'lucide-react'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { FormField } from '@/components/form-field'
import { PasswordInput } from '@/components/password-input'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api } from '@/lib/api'
import type { CreateUserRequest, User } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { newPassword, username } from '@/lib/validation'

const schema = z.object({
  username,
  password: newPassword(),
  role: z.enum(['user', 'admin']),
})
type Values = z.infer<typeof schema>
const DEFAULTS: Values = { username: '', password: '', role: 'user' }

export function CreateUserCard() {
  const form = useForm<Values>({ resolver: zodResolver(schema), defaultValues: DEFAULTS })
  const create = useApiMutation({
    mutationFn: (body: CreateUserRequest) => api.post<User>('/users', body),
    invalidate: [keys.users],
    success: '后台用户已创建',
    onSuccess: () => form.reset(DEFAULTS),
  })

  return (
    <Card className="self-start">
      <CardHeader>
        <CardTitle>新建用户</CardTitle>
      </CardHeader>
      <CardContent>
        <form onSubmit={form.handleSubmit(values => create.mutate(values))} noValidate>
          <FieldGroup>
            <FormField control={form.control} name="username" label="用户名">
              {field => <Input {...field} autoComplete="off" />}
            </FormField>
            <FormField control={form.control} name="password" label="密码" description="至少 8 位">
              {field => <PasswordInput {...field} autoComplete="new-password" />}
            </FormField>
            <FormField control={form.control} name="role" label="角色">
              {field => (
                <Select value={field.value} onValueChange={field.onChange}>
                  <SelectTrigger id={field.id} aria-invalid={field['aria-invalid']} className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="user">普通用户</SelectItem>
                    <SelectItem value="admin">管理员</SelectItem>
                  </SelectContent>
                </Select>
              )}
            </FormField>
            <Field>
              <Button type="submit" disabled={create.isPending}>
                {create.isPending ? <Spinner /> : <PlusIcon />}
                创建
              </Button>
            </Field>
          </FieldGroup>
        </form>
      </CardContent>
    </Card>
  )
}
