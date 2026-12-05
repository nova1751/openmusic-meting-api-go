import { toast } from 'sonner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, LONG_TIMEOUT_MS, segment } from '@/lib/api'
import type { Account, UpdateAccountRequest } from '@/lib/api-types'
import { keys } from '@/lib/queries'

/** Mutations for one account; all refresh the account list on success. */
export function useAccountActions(account: Account) {
  const path = `/accounts/${segment(account.id)}`
  const invalidate = [keys.accounts]

  const update = useApiMutation({
    mutationFn: (body: UpdateAccountRequest) => api.patch<Account>(path, body),
    invalidate,
    success: (_, body) => {
      if (body.fmPriority !== undefined) return body.fmPriority ? '已设为漫游优先账号' : '已取消漫游优先'
      if (body.active !== undefined) return body.active ? '账号已启用' : '账号已停用'
      return '账号已更新'
    },
  })

  const verify = useApiMutation({
    mutationFn: () => api.post<Account>(`${path}/verify`, undefined, { timeoutMs: LONG_TIMEOUT_MS }),
    invalidate,
    success: result => (result.valid ? '账号验证通过' : undefined),
    onSuccess: result => {
      if (!result.valid) toast.error(result.validationError || '账号验证失败，请重新登录')
    },
  })

  const refresh = useApiMutation({
    mutationFn: () => api.post<Account>(`${path}/refresh`, undefined, { timeoutMs: LONG_TIMEOUT_MS }),
    invalidate,
    success: result => (result.valid ? 'QQ 音乐账号已续期' : '新凭据已保存，请重新验证账号'),
  })

  const remove = useApiMutation({
    mutationFn: () => api.delete(path),
    invalidate,
    success: '音源账号已删除',
  })

  const pending = update.isPending || verify.isPending || refresh.isPending || remove.isPending
  return { update, verify, refresh, remove, pending }
}
