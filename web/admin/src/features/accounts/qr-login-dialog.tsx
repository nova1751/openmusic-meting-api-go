import { CircleAlertIcon, CircleCheckIcon, SmartphoneIcon } from 'lucide-react'
import { useId, useState } from 'react'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Spinner } from '@/components/ui/spinner'
import type { Platform, QRStatus } from '@/lib/api-types'
import { cn } from '@/lib/utils'
import { PlatformSelect } from './platform-select'
import { useQRLogin } from './use-qr-login'

export type QRPlatform = Exclude<Platform, 'qishui'>

const QR_PLATFORMS: readonly QRPlatform[] = ['netease', 'tencent', 'kugou']

const STATUS_TEXT: Partial<Record<QRStatus, string>> = {
  scanned: '已扫码，请在手机上确认。',
  confirmed: '登录成功，账号已保存。',
  expired: '二维码已过期，请重新生成。',
  error: '扫码连接或登录失败，请重试。',
}

interface QRLoginDialogProps {
  open: boolean
  initialPlatform: QRPlatform
  onOpenChange: (open: boolean) => void
  onManualQishui?: () => void
}

export function QRLoginDialog({ open, initialPlatform, onOpenChange, onManualQishui }: QRLoginDialogProps) {
  const id = useId()
  const [platform, setPlatform] = useState<QRPlatform>(initialPlatform)
  const [imageError, setImageError] = useState(false)
  const qr = useQRLogin()
  const { status, failure, image: imageSrc, starting } = qr

  const start = () => {
    setImageError(false)
    void qr.start(platform)
  }

  function handlePlatformChange(next: Platform) {
    setPlatform(next as QRPlatform)
    setImageError(false)
    if (status || starting) qr.reset()
  }

  function handleOpenChange(next: boolean) {
    if (!next) {
      setImageError(false)
      qr.reset()
    }
    onOpenChange(next)
  }

  const message = failure || (status && (STATUS_TEXT[status] ?? '请使用所选音乐 App 扫码。'))
  const done = status === 'confirmed'
  const failed = status === 'error' || status === 'expired'

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>扫码登录</DialogTitle>
          <DialogDescription>支持网易云、QQ 与酷狗音乐纯协议扫码，使用对应音乐 App 扫码确认即可。</DialogDescription>
        </DialogHeader>
        <div className="flex items-end gap-2">
          <Field className="flex-1">
            <FieldLabel htmlFor={`${id}-platform`}>扫码平台</FieldLabel>
            <PlatformSelect
              id={`${id}-platform`}
              platforms={QR_PLATFORMS}
              value={platform}
              onValueChange={handlePlatformChange}
            />
          </Field>
          <Button onClick={start} disabled={starting}>
            {starting && <Spinner />}
            {status ? '重新生成' : '生成二维码'}
          </Button>
        </div>
        {status && (
          <div className="flex flex-col items-center gap-4 rounded-lg border p-4">
            {imageSrc && !done && (
              imageError ? (
                <div className="text-muted-foreground flex size-56 flex-col items-center justify-center gap-2 rounded-md border border-dashed text-center text-xs">
                  <CircleAlertIcon className="text-destructive size-5" />
                  <span>二维码加载失败，请点击「重新生成」</span>
                </div>
              ) : (
                <img
                  src={imageSrc}
                  alt="使用所选音乐 App 扫描二维码"
                  width={224}
                  height={224}
                  onError={() => setImageError(true)}
                  className={cn('rounded-md bg-white p-2', failed && 'opacity-30')}
                />
              )
            )}
            <p
              role="status"
              aria-live="polite"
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
        <p className="text-muted-foreground text-xs leading-relaxed">
          汽水音乐需通过本机 Chrome 登录后复制 Cookie 添加。
          {onManualQishui && (
            <button
              type="button"
              onClick={() => {
                handleOpenChange(false)
                onManualQishui()
              }}
              className="text-foreground ml-1 underline underline-offset-4 hover:opacity-80"
            >
              前往手动添加汽水账号
            </button>
          )}
        </p>
      </DialogContent>
    </Dialog>
  )
}
