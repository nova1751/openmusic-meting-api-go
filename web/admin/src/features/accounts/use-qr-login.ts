import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { api, imageUrl } from '@/lib/api'
import type { CreateQRRequest, Platform, QRPollResponse, QRStatus } from '@/lib/api-types'
import { keys } from '@/lib/queries'
import { errorMessage } from '@/lib/utils'

const POLL_INTERVAL = 2500
const KEEP_POLLING: QRStatus[] = ['waiting', 'scanned']

export interface QRLoginState {
  status?: QRStatus
  failure: string
  image: string
  /** Set while Qishui asks for its second verification in the sandbox page. */
  verifyKey: string
}

const IDLE: QRLoginState = { failure: '', image: '', verifyKey: '' }

/**
 * Creates a QR code on the server and polls its status until it settles.
 * Each start or reset invalidates the previous code's in-flight requests.
 */
export function useQRLogin() {
  const queryClient = useQueryClient()
  const [state, setState] = useState<QRLoginState>(IDLE)
  const [starting, setStarting] = useState(false)
  // Non-zero while polling; a new value restarts the polling loop.
  const [polling, setPolling] = useState(0)
  const generation = useRef(0)

  useEffect(() => {
    if (!polling) return
    let cancelled = false
    let timer = 0
    async function tick() {
      try {
        const result = await api.post<QRPollResponse>('/qr/poll')
        if (cancelled) return
        setState(current => ({ ...current, status: result.status, verifyKey: result.verifyKey ?? '' }))
        if (KEEP_POLLING.includes(result.status)) {
          timer = window.setTimeout(tick, POLL_INTERVAL)
          return
        }
        setPolling(0)
        if (result.status === 'confirmed') {
          await queryClient.invalidateQueries({ queryKey: keys.accounts })
          toast.success('扫码登录成功，账号已保存')
        }
      } catch (cause) {
        if (cancelled) return
        setState(current => ({ ...current, status: 'error', failure: errorMessage(cause) }))
        setPolling(0)
      }
    }
    timer = window.setTimeout(tick, POLL_INTERVAL)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [polling, queryClient])

  async function start(platform: Platform) {
    const current = ++generation.current
    setPolling(0)
    setState(IDLE)
    setStarting(true)
    try {
      await api.post('/qr', { platform } satisfies CreateQRRequest)
      if (current !== generation.current) return
      setState({ ...IDLE, status: 'waiting', image: imageUrl('/qr/image') })
      setPolling(current)
    } catch (cause) {
      if (current === generation.current) toast.error(errorMessage(cause))
    } finally {
      if (current === generation.current) setStarting(false)
    }
  }

  /** Continues polling after the Qishui sandbox reports completion. */
  function resume() {
    setState(current => ({ ...current, verifyKey: '' }))
    setPolling(++generation.current)
  }

  function reset() {
    generation.current++
    setPolling(0)
    setStarting(false)
    setState(IDLE)
  }

  return { ...state, starting, start, resume, reset }
}
