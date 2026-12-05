import { useQueryClient } from '@tanstack/react-query'
import { ExternalLinkIcon, KeyRoundIcon, QrCodeIcon, RotateCwIcon } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, ApiError, LONG_TIMEOUT_MS, segment } from '@/lib/api'
import type { RetryPlayResponse, TencentChallenge } from '@/lib/api-types'
import { keys } from '@/lib/queries'

interface QQVerificationDialogProps {
  challenge: TencentChallenge
  onClose: () => void
  onResolved: () => void
  onRescanQQ: () => void
  onEditCookie: () => void
}

function safeChallengeUrl(raw: string): string | null {
  try {
    const parsed = new URL(raw)
    if (parsed.protocol === 'https:' && parsed.hostname === 'c.y.qq.com') {
      return parsed.toString()
    }
  } catch {
    // Ignore malformed challenge URLs.
  }
  return null
}

/** Guides the operator to resolve a QQ Music verification challenge using their local Chrome or QR re-login. */
export function QQVerificationDialog({
  challenge,
  onClose,
  onResolved,
  onRescanQQ,
  onEditCookie,
}: QQVerificationDialogProps) {
  const queryClient = useQueryClient()
  const verifyUrl = safeChallengeUrl(challenge.url)
  const retry = useApiMutation({
    mutationFn: () =>
      api.post<RetryPlayResponse>(`/accounts/${segment(challenge.accountId)}/challenge/retry`, undefined, {
        timeoutMs: LONG_TIMEOUT_MS,
      }),
    invalidate: [keys.challenges],
    success: result => (result.passed ? 'QQ 音乐播放链接已恢复' : undefined),
    onSuccess: result => {
      if (result.passed) onResolved()
      else toast.error('播放仍需验证，建议重新扫码登录或更新 Cookie 后重试')
    },
    onError: error => {
      if (error instanceof ApiError && error.status === 400) {
        void queryClient.invalidateQueries({ queryKey: keys.challenges })
      }
    },
  })

  return (
    <Dialog open onOpenChange={open => !open && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>QQ 音乐账号验证引导</DialogTitle>
          <DialogDescription>
            {challenge.nickname || '该 QQ 音乐账号'} 触发了上游安全校验。服务端不运行无头浏览器，请按以下任一方式在本机完成恢复。
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-3 text-sm">
          <div className="rounded-lg border p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="font-medium">方式一：重新扫码登录（推荐）</p>
              <Button size="sm" onClick={onRescanQQ}>
                <QrCodeIcon />
                重新扫码 QQ
              </Button>
            </div>
            <p className="text-muted-foreground mt-1.5 text-xs leading-relaxed">
              直接获取新的登录与续期凭据，不受本机与服务器出口 IP 不一致影响。
            </p>
          </div>

          <div className="rounded-lg border p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="font-medium">方式二：在本机 Chrome 打开验证页</p>
              <Button size="sm" variant="outline" asChild>
                <a href={verifyUrl ?? 'https://y.qq.com/'} target="_blank" rel="noopener noreferrer">
                  <ExternalLinkIcon />
                  打开 QQ 验证页
                </a>
              </Button>
            </div>
            <p className="text-muted-foreground mt-1.5 text-xs leading-relaxed">
              在 Chrome 登录同一 QQ 音乐账号并完成滑块验证，完成后点击下方「重试播放」检测是否恢复。
            </p>
          </div>

          <div className="rounded-lg border p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="font-medium">方式三：从本机 Chrome 复制新 Cookie</p>
              <Button size="sm" variant="outline" onClick={onEditCookie}>
                <KeyRoundIcon />
                更新 Cookie
              </Button>
            </div>
            <p className="text-muted-foreground mt-1.5 text-xs leading-relaxed">
              在 Chrome 开发者工具中复制已通过验证的 uin 与 qqmusic_key 替换当前账号凭据。
            </p>
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>关闭</Button>
          <Button onClick={() => retry.mutate()} disabled={retry.isPending}>
            {retry.isPending ? <Spinner /> : <RotateCwIcon />}
            重试播放
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
