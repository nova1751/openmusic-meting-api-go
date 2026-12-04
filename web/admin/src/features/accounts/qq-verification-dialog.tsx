import { RotateCwIcon, ShieldOffIcon } from 'lucide-react'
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
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Spinner } from '@/components/ui/spinner'
import { useApiMutation } from '@/hooks/use-api-mutation'
import { api, ApiError, segment } from '@/lib/api'
import type { RetryPlayResponse } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { FRAME_HEIGHT, FRAME_WIDTH } from './challenge-pointer'
import { useChallengeFrame } from './use-challenge-frame'
import { useChallengePointer } from './use-challenge-pointer'

interface QQVerificationDialogProps {
  accountId: string
  onClose: () => void
  onResolved: () => void
}

/** Streams the server-side QQ verification page and forwards pointer input. */
export function QQVerificationDialog({ accountId, onClose, onResolved }: QQVerificationDialogProps) {
  const base = `/accounts/${segment(accountId)}/challenge`
  const frame = useChallengeFrame(`${base}/frame`)
  const onPointer = useChallengePointer(base, !frame.closed)

  async function close() {
    try {
      await api.delete(base)
    } catch (cause) {
      // Closing is best effort; the server also expires the browser.
      if (!(cause instanceof ApiError && (cause.status === 401 || cause.status === 404))) {
        console.warn('closing the QQ verification window failed', cause)
      }
    }
    onClose()
  }

  const retry = useApiMutation({
    mutationFn: () => api.post<RetryPlayResponse>(`${base}/retry`),
    invalidate: [keys.challenges],
    success: result => (result.passed ? 'QQ 音乐播放链接已恢复' : undefined),
    onSuccess: result => {
      if (result.passed) onResolved()
      else toast.error('播放仍需验证，请先完成验证')
    },
  })

  return (
    <Dialog open onOpenChange={open => !open && close()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>QQ 音乐账号验证</DialogTitle>
          <DialogDescription>在下方窗口完成 QQ 音乐的官方验证，然后重试播放。</DialogDescription>
        </DialogHeader>
        {frame.closed ? (
          <Empty className="border">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <ShieldOffIcon />
              </EmptyMedia>
              <EmptyTitle>验证窗口已关闭</EmptyTitle>
              <EmptyDescription>窗口可能已过期。请重新连接；仍无法显示时，关闭后重新打开 QQ 验证。</EmptyDescription>
            </EmptyHeader>
            <EmptyContent>
              <Button variant="outline" size="sm" onClick={frame.reconnect}>
                <RotateCwIcon />
                重新连接
              </Button>
            </EmptyContent>
          </Empty>
        ) : (
          <img
            src={frame.src}
            onLoad={frame.onLoad}
            onError={frame.onError}
            alt="QQ 音乐验证窗口"
            width={FRAME_WIDTH}
            height={FRAME_HEIGHT}
            draggable={false}
            onPointerDown={onPointer}
            onPointerMove={onPointer}
            onPointerUp={onPointer}
            onPointerCancel={onPointer}
            className="bg-muted mx-auto block h-auto max-h-[65dvh] w-auto max-w-full touch-none rounded-md border select-none"
          />
        )}
        <DialogFooter>
          <Button variant="outline" onClick={close}>关闭验证窗口</Button>
          <Button onClick={() => retry.mutate()} disabled={retry.isPending}>
            {retry.isPending ? <Spinner /> : <RotateCwIcon />}
            重试播放
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
