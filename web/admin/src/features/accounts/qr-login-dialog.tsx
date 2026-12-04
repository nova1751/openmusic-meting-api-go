import { CircleAlertIcon, CircleCheckIcon, QrCodeIcon, SmartphoneIcon } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Spinner } from '@/components/ui/spinner'
import type { Platform, QRStatus } from '@/lib/api-types'
import { cn } from '@/lib/utils'
import { PlatformSelect } from './platform-select'
import { useQRLogin } from './use-qr-login'

const VERIFY_COMPLETE = 'qishui-second-verify-complete'

const STATUS_TEXT: Partial<Record<QRStatus, string>> = {
  scanned: '已扫码，请在手机上确认。',
  second_verify: '请完成汽水音乐二次验证。',
  confirmed: '登录成功，账号已保存。',
  expired: '二维码已过期，请重新生成。',
  error: '扫码连接或登录失败，请重试。',
}

interface QRLoginDialogProps {
  /** Show only the icon on small screens; the label stays available to screen readers. */
  compact?: boolean
}

export function QRLoginDialog({ compact = false }: QRLoginDialogProps) {
  const id = useId()
  const [open, setOpen] = useState(false)
  const [platform, setPlatform] = useState<Platform>('netease')
  const qr = useQRLogin()
  const { status, failure, image: imageSrc, verifyKey, starting, resume } = qr
  const frame = useRef<HTMLIFrameElement>(null)

  // The sandboxed verification page reports completion with postMessage.
  // resume is stable, so the listener only changes with the verification key.
  useEffect(() => {
    if (!verifyKey) return
    function onMessage(event: MessageEvent) {
      if (event.origin !== 'null' || event.source !== frame.current?.contentWindow) return
      if (event.data?.type !== VERIFY_COMPLETE || event.data?.key !== verifyKey) return
      resume()
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  }, [verifyKey, resume])

  const start = () => qr.start(platform)

  function changeOpen(next: boolean) {
    setOpen(next)
    if (!next) qr.reset()
  }

  const message = failure || (status && (STATUS_TEXT[status] ?? '请使用所选音乐 App 扫码。'))
  const done = status === 'confirmed'
  const failed = status === 'error' || status === 'expired'

  return (
    <Dialog open={open} onOpenChange={changeOpen}>
      <DialogTrigger asChild>
        <Button size="sm">
          <QrCodeIcon />
          <span className={cn(compact && 'max-sm:sr-only')}>扫码登录</span>
        </Button>
      </DialogTrigger>
      <DialogContent className={cn(verifyKey && 'sm:max-w-[584px]')}>
        <DialogHeader>
          <DialogTitle>扫码登录</DialogTitle>
          <DialogDescription>选择平台后生成二维码，使用对应音乐 App 扫码确认。</DialogDescription>
        </DialogHeader>
        <div className="flex items-end gap-2">
          <Field className="flex-1">
            <FieldLabel htmlFor={`${id}-platform`}>扫码平台</FieldLabel>
            <PlatformSelect id={`${id}-platform`} value={platform} onValueChange={setPlatform} />
          </Field>
          <Button onClick={start} disabled={starting}>
            {starting && <Spinner />}
            {status ? '重新生成' : '生成二维码'}
          </Button>
        </div>
        {status && (
          <div className="flex flex-col items-center gap-4 rounded-lg border p-4">
            {verifyKey ? (
              <iframe
                ref={frame}
                src={`/admin/qr/qishui/security/security_host.html?key=${encodeURIComponent(verifyKey)}`}
                sandbox="allow-scripts"
                title="汽水音乐二次验证"
                width={520}
                height={650}
                className="max-w-full rounded-md border"
              />
            ) : (
              imageSrc && !done && (
                <img
                  src={imageSrc}
                  alt="使用所选音乐 App 扫描二维码"
                  width={224}
                  height={224}
                  className={cn('rounded-md bg-white p-2', failed && 'opacity-30')}
                />
              )
            )}
            <p
              className={cn(
                'flex items-center gap-2 text-sm',
                failed ? 'text-destructive' : done ? 'text-success' : 'text-muted-foreground',
              )}
            >
              {failed ? <CircleAlertIcon className="size-4" /> : done ? <CircleCheckIcon className="size-4" />
                : <SmartphoneIcon className="size-4" />}
              {message}
            </p>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
