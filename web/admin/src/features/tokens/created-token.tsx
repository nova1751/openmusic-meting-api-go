import { CheckIcon, CopyIcon, KeyRoundIcon } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from '@/components/ui/input-group'

interface CreatedTokenProps {
  token: string
  onDismiss: () => void
}

/** One-time display of a newly created token with a copy action. */
export function CreatedToken({ token, onDismiss }: CreatedTokenProps) {
  const [copied, setCopied] = useState(false)

  async function copy() {
    try {
      await navigator.clipboard.writeText(token)
      setCopied(true)
    } catch {
      toast.error('无法访问剪贴板，请手动复制')
    }
  }

  return (
    <Alert>
      <KeyRoundIcon />
      <AlertTitle className="line-clamp-none">请立即复制新 Token，离开后将无法再次查看</AlertTitle>
      <AlertDescription className="flex w-full min-w-0 flex-col gap-2 sm:flex-row sm:items-center">
        <InputGroup className="min-w-0 flex-1">
          <InputGroupInput readOnly value={token} aria-label="新 Token" className="font-mono text-xs" onFocus={event => event.currentTarget.select()} />
          <InputGroupAddon align="inline-end">
            <InputGroupButton onClick={copy} aria-label={copied ? '已复制' : '复制 Token'}>
              {copied ? <CheckIcon /> : <CopyIcon />}
              {copied ? '已复制' : '复制'}
            </InputGroupButton>
          </InputGroupAddon>
        </InputGroup>
        <Button size="sm" variant="outline" onClick={onDismiss}>完成</Button>
      </AlertDescription>
    </Alert>
  )
}
