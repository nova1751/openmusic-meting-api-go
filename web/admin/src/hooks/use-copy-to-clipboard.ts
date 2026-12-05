import { useCallback, useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'

/** Copies text via Clipboard API with a legacy fallback, resetting `copied` after 2s. */
export function useCopyToClipboard(successMessage?: string) {
  const [copied, setCopied] = useState(false)
  const timer = useRef<number | undefined>(undefined)

  useEffect(() => () => {
    if (timer.current !== undefined) window.clearTimeout(timer.current)
  }, [])

  const copy = useCallback(async (text: string) => {
    let ok = false
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(text)
        ok = true
      } catch {
        // Fall back to execCommand below.
      }
    }
    if (!ok && typeof document !== 'undefined') {
      const el = document.createElement('textarea')
      el.value = text
      el.setAttribute('readonly', '')
      el.style.position = 'fixed'
      el.style.opacity = '0'
      document.body.appendChild(el)
      el.select()
      try {
        ok = document.execCommand('copy')
      } catch {
        ok = false
      } finally {
        document.body.removeChild(el)
      }
    }
    if (!ok) {
      toast.error('无法访问剪贴板，请手动复制')
      return false
    }
    setCopied(true)
    if (successMessage) toast.success(successMessage)
    if (timer.current !== undefined) window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => setCopied(false), 2000)
    return true
  }, [successMessage])

  return { copied, copy }
}
