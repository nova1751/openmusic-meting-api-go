import { RotateCwIcon } from 'lucide-react'
import { useEffect, useRef, type PointerEvent } from 'react'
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
import { api, imageUrl, segment } from '@/lib/api'
import type { PointerEvent as RemotePointer, RetryPlayResponse } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { errorMessage } from '@/lib/utils'

// The remote browser viewport the frame image is captured from.
const FRAME_WIDTH = 400
const FRAME_HEIGHT = 720
const FRAME_REFRESH = 400
const MOVE_THROTTLE = 50

// A cancelled pointer releases the remote button like pointerup.
const POINTER_TYPES: Record<string, 'down' | 'move' | 'up' | undefined> = {
  pointerdown: 'down',
  pointermove: 'move',
  pointerup: 'up',
  pointercancel: 'up',
}

interface QQVerificationDialogProps {
  accountId: string
  onClose: () => void
  onResolved: () => void
}

/** Streams the server-side QQ verification page and forwards pointer input. */
export function QQVerificationDialog({ accountId, onClose, onResolved }: QQVerificationDialogProps) {
  const image = useRef<HTMLImageElement>(null)
  const dragging = useRef(false)
  const lastMove = useRef(0)
  // Pointer events are sent strictly in order so drags replay correctly.
  const queue = useRef<Promise<unknown>>(Promise.resolve())
  const base = `/accounts/${segment(accountId)}/challenge`

  useEffect(() => {
    let timer: number
    const refresh = () => {
      if (image.current) image.current.src = imageUrl(`${base}/frame`)
      timer = window.setTimeout(refresh, FRAME_REFRESH)
    }
    refresh()
    return () => window.clearTimeout(timer)
  }, [base])

  function onPointer(event: PointerEvent<HTMLImageElement>) {
    const type = POINTER_TYPES[event.type]
    if (!type || (!dragging.current && type !== 'down')) return
    if (type === 'move' && Date.now() - lastMove.current < MOVE_THROTTLE) return
    lastMove.current = Date.now()
    if (type === 'down') {
      dragging.current = true
      event.currentTarget.setPointerCapture(event.pointerId)
    }
    if (type === 'up') dragging.current = false
    const bounds = event.currentTarget.getBoundingClientRect()
    const body: RemotePointer = {
      type,
      x: (event.clientX - bounds.left) * FRAME_WIDTH / bounds.width,
      y: (event.clientY - bounds.top) * FRAME_HEIGHT / bounds.height,
    }
    queue.current = queue.current
      .then(() => api.post(`${base}/pointer`, body))
      .catch(cause => toast.error(errorMessage(cause)))
  }

  async function close() {
    try {
      await api.delete(base)
    } catch {
      // Closing is best effort; the server also expires the browser.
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
        <img
          ref={image}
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
